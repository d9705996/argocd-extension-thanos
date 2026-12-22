// Package thanos is a small client for the Prometheus HTTP API as Thanos Query
// (or Query Frontend) serves it. It also works against Prometheus, Mimir or
// any other compatible API; the Thanos-only parts (dedup, partial responses,
// downsampling, the stores endpoint) are then simply ignored or reported as
// unavailable.
package thanos

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound is returned when an endpoint does not exist (e.g. /api/v1/stores
// on plain Prometheus).
var ErrNotFound = errors.New("endpoint not found")

type Config struct {
	URL                string            // e.g. http://thanos-query.monitoring.svc:9090
	TokenFile          string            // bearer token, re-read on each call
	CAFile             string            // extra CA for https
	InsecureSkipVerify bool              // only for testing
	Headers            map[string]string // e.g. THANOS-TENANT, X-Scope-OrgID
	Timeout            time.Duration     // per request, default 30s
	MaxConcurrent      int               // parallel requests, default 8
}

type Client struct {
	base    string
	http    *http.Client
	cfg     Config
	limiter chan struct{}
}

func New(cfg Config) (*Client, error) {
	if cfg.URL == "" {
		return nil, errors.New("THANOS_URL is not set")
	}
	if _, err := url.Parse(cfg.URL); err != nil {
		return nil, fmt.Errorf("invalid THANOS_URL: %w", err)
	}
	tlsConf := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.InsecureSkipVerify} //nolint:gosec // opt-in
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read THANOS_CA_FILE: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid THANOS_CA_FILE")
		}
		tlsConf.RootCAs = pool
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 8
	}
	return &Client{
		base:    strings.TrimRight(cfg.URL, "/"),
		http:    &http.Client{Timeout: cfg.Timeout, Transport: &http.Transport{TLSClientConfig: tlsConf, Proxy: http.ProxyFromEnvironment}},
		cfg:     cfg,
		limiter: make(chan struct{}, cfg.MaxConcurrent),
	}, nil
}

// Sample is one element of an instant vector.
type Sample struct {
	Metric map[string]string
	Value  float64
}

// Series is one element of a range matrix. Points are [unix seconds, value];
// NaN and infinite values are dropped (JSON can't carry them).
type Series struct {
	Metric map[string]string `json:"metric"`
	Points [][2]float64      `json:"points"`
}

type apiResponse struct {
	Status    string          `json:"status"`
	Data      json.RawMessage `json:"data"`
	ErrorType string          `json:"errorType"`
	Error     string          `json:"error"`
	Warnings  []string        `json:"warnings"`
}

type queryData struct {
	ResultType string          `json:"resultType"`
	Result     json.RawMessage `json:"result"`
}

// Thanos specific query parameters: deduplicate HA replicas, return what the
// reachable stores have (with a warning) instead of failing, and let Thanos
// pick downsampled data for long ranges.
func thanosParams(v url.Values) url.Values {
	v.Set("dedup", "true")
	v.Set("partial_response", "true")
	v.Set("max_source_resolution", "auto")
	return v
}

// Query evaluates an instant query at t (zero: now).
func (c *Client) Query(ctx context.Context, expr string, t time.Time) ([]Sample, []string, error) {
	v := thanosParams(url.Values{"query": {expr}})
	if !t.IsZero() {
		v.Set("time", formatTime(t))
	}
	var d queryData
	warnings, err := c.post(ctx, "/api/v1/query", v, &d)
	if err != nil {
		return nil, warnings, err
	}
	switch d.ResultType {
	case "vector":
		var raw []struct {
			Metric map[string]string `json:"metric"`
			Value  [2]any            `json:"value"`
		}
		if err := json.Unmarshal(d.Result, &raw); err != nil {
			return nil, warnings, err
		}
		out := make([]Sample, 0, len(raw))
		for _, r := range raw {
			if f, ok := parseValue(r.Value[1]); ok {
				out = append(out, Sample{Metric: r.Metric, Value: f})
			}
		}
		return out, warnings, nil
	case "scalar":
		var raw [2]any
		if err := json.Unmarshal(d.Result, &raw); err != nil {
			return nil, warnings, err
		}
		if f, ok := parseValue(raw[1]); ok {
			return []Sample{{Metric: map[string]string{}, Value: f}}, warnings, nil
		}
		return nil, warnings, nil
	default:
		return nil, warnings, fmt.Errorf("unexpected result type %q", d.ResultType)
	}
}

// QueryRange evaluates a range query.
func (c *Client) QueryRange(ctx context.Context, expr string, start, end time.Time, step time.Duration) ([]Series, []string, error) {
	v := thanosParams(url.Values{
		"query": {expr},
		"start": {formatTime(start)},
		"end":   {formatTime(end)},
		"step":  {strconv.FormatFloat(step.Seconds(), 'f', -1, 64)},
	})
	var d queryData
	warnings, err := c.post(ctx, "/api/v1/query_range", v, &d)
	if err != nil {
		return nil, warnings, err
	}
	if d.ResultType != "matrix" {
		return nil, warnings, fmt.Errorf("unexpected result type %q", d.ResultType)
	}
	var raw []struct {
		Metric map[string]string `json:"metric"`
		Values [][2]any          `json:"values"`
	}
	if err := json.Unmarshal(d.Result, &raw); err != nil {
		return nil, warnings, err
	}
	out := make([]Series, 0, len(raw))
	for _, r := range raw {
		s := Series{Metric: r.Metric, Points: make([][2]float64, 0, len(r.Values))}
		for _, p := range r.Values {
			ts, ok1 := p[0].(float64)
			f, ok2 := parseValue(p[1])
			if ok1 && ok2 {
				s.Points = append(s.Points, [2]float64{ts, f})
			}
		}
		out = append(out, s)
	}
	return out, warnings, nil
}

// Get reads any other API endpoint (alerts, stores, label values) into out,
// which receives the "data" field.
func (c *Client) Get(ctx context.Context, path string, params url.Values, out any) ([]string, error) {
	u := c.base + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return c.do(req, out)
}

func (c *Client) post(ctx context.Context, path string, form url.Values, out any) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req, out)
}

func (c *Client) do(req *http.Request, out any) (_ []string, resultErr error) {
	select {
	case c.limiter <- struct{}{}:
		defer func() { <-c.limiter }()
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range c.cfg.Headers {
		req.Header.Set(k, v)
	}
	if c.cfg.TokenFile != "" {
		tok, err := os.ReadFile(c.cfg.TokenFile)
		if err != nil {
			return nil, fmt.Errorf("read THANOS_TOKEN_FILE: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tok)))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close metrics response: %w", err))
		}
	}()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	var r apiResponse
	if err := json.Unmarshal(body, &r); err != nil {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("%s %s: %s: %s", req.Method, req.URL.Path, resp.Status, msg)
	}
	if r.Status != "success" {
		return r.Warnings, fmt.Errorf("%s: %s", r.ErrorType, r.Error)
	}
	if out != nil {
		if err := json.Unmarshal(r.Data, out); err != nil {
			return r.Warnings, err
		}
	}
	return r.Warnings, nil
}

func formatTime(t time.Time) string {
	return strconv.FormatFloat(float64(t.UnixMilli())/1000, 'f', 3, 64)
}

func parseValue(v any) (float64, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// Quote returns s as a PromQL string literal (PromQL strings use Go escaping).
func Quote(s string) string { return strconv.Quote(s) }
