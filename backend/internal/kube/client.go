// Package kube is a deliberately tiny Kubernetes REST client. The backend only
// reads Argo CD Applications in the cluster it runs in: metrics come from
// Thanos, so it needs no credentials for any other cluster.
package kube

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const saDir = "/var/run/secrets/kubernetes.io/serviceaccount"

// ErrNotFound is returned for HTTP 404 responses.
var ErrNotFound = errors.New("not found")

// Getter is the subset of Client the backend uses (lets tests fake the API).
type Getter interface {
	Get(ctx context.Context, path string, out any) error
}

type Client struct {
	baseURL   string
	http      *http.Client
	tokenPath string // service account token, re-read on each call (it rotates)
}

// New builds a client. If KUBE_API_URL is set (e.g. http://127.0.0.1:8001 from
// `kubectl proxy`) it is used without auth; otherwise in-cluster config is used.
func New() (*Client, error) {
	if u := os.Getenv("KUBE_API_URL"); u != "" {
		return &Client{baseURL: strings.TrimRight(u, "/"), http: &http.Client{Timeout: 15 * time.Second}}, nil
	}
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	if host == "" || port == "" {
		return nil, errors.New("not running in a cluster and KUBE_API_URL is not set")
	}
	caPEM, err := os.ReadFile(saDir + "/ca.crt")
	if err != nil {
		return nil, fmt.Errorf("read CA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("invalid service account CA")
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	return &Client{
		baseURL:   "https://" + JoinHostPort(host, port),
		tokenPath: saDir + "/token",
		http:      &http.Client{Timeout: 15 * time.Second, Transport: tr},
	}, nil
}

// JoinHostPort brackets IPv6 hosts.
func JoinHostPort(host, port string) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}

// Get performs GET on an API path and decodes the JSON body into out.
func (c *Client) Get(ctx context.Context, path string, out any) (resultErr error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if c.tokenPath != "" {
		tok, err := os.ReadFile(c.tokenPath)
		if err != nil {
			return fmt.Errorf("read token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tok)))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close Kubernetes response: %w", err))
		}
	}()
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("GET %s: %s: %s", path, resp.Status, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
