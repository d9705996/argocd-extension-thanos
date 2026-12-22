// Package server exposes the HTTP API that Argo CD's proxy extension forwards
// /extensions/thanos/* requests to.
//
// Trust model: Argo CD authenticates the user and checks that they may `get`
// the application and `invoke` the extension before forwarding, then sets the
// Argocd-* headers. The backend therefore must only be reachable from
// argocd-server (see the NetworkPolicy in deploy/). Every query it runs is
// built here from the Application read from the cluster: limited to the
// application's cluster label value and namespaces. Users never send PromQL.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/argocd"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/kube"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/metrics"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

const (
	headerApp     = "Argocd-Application-Name"
	InClusterURL  = "https://kubernetes.default.svc"
	InClusterName = "in-cluster"

	chartPoints    = 240
	impactSyncs    = 5
	maxImpactSyncs = 10
	sizingTTL      = 5 * time.Minute
)

type Server struct {
	Kube          kube.Getter // Argo CD's cluster: Applications are read here
	Thanos        metrics.Querier
	Clusters      ClusterMap
	Labels        metrics.Labels
	GrafanaAlerts bool
	Panels        []metrics.Panel
	Snapshots     *metrics.Snapshots
	ThanosUIURL   string // optional: links "open in Thanos" to this UI
	Log           *slog.Logger
	Now           func() time.Time

	mu     sync.Mutex
	impact map[string]metrics.SyncImpact // complete comparisons never change
	sizing map[string]sizingEntry
}

type sizingEntry struct {
	at   time.Time
	resp RightsizingResponse
}

type errorBody struct {
	Error string `json:"error"`
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte("ok")); err != nil {
			s.Log.Error("write health response", "err", err)
		}
	})
	mux.HandleFunc("GET /api/v1/summary", s.summary)
	mux.HandleFunc("GET /api/v1/panels", s.panels)
	mux.HandleFunc("GET /api/v1/metrics", s.metrics)
	mux.HandleFunc("GET /api/v1/alerts", s.alerts)
	mux.HandleFunc("GET /api/v1/impact", s.impactHandler)
	mux.HandleFunc("GET /api/v1/rightsizing", s.rightsizing)
	mux.HandleFunc("GET /api/v1/thanos", s.thanosStatus)
	return mux
}

// appCtx is what every request starts from.
type appCtx struct {
	app     *argocd.Application
	cluster Cluster
	scope   metrics.Scope
}

// load reads the application named in the request header and resolves its
// cluster. On failure it writes the error response.
func (s *Server) load(w http.ResponseWriter, r *http.Request) (*appCtx, bool) {
	appNS, appName, err := argocd.ParseAppHeader(r.Header.Get(headerApp))
	if err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	app, err := argocd.Get(r.Context(), s.Kube, appNS, appName)
	if err != nil {
		if errors.Is(err, kube.ErrNotFound) {
			s.fail(w, http.StatusNotFound, "application not found")
			return nil, false
		}
		s.Log.Error("get application", "app", appNS+"/"+appName, "err", err)
		s.fail(w, http.StatusBadGateway, "could not read application")
		return nil, false
	}
	c, err := s.Clusters.Resolve(app.Spec.Destination)
	if err != nil {
		s.fail(w, http.StatusNotImplemented, err.Error())
		return nil, false
	}
	return &appCtx{
		app:     app,
		cluster: c,
		scope: metrics.Scope{
			ClusterLabel: s.Clusters.Label, Cluster: c.Value,
			Namespaces: app.Namespaces(), Workloads: metrics.Workloads(app), Labels: s.Labels,
		},
	}, true
}

// ---- summary -------------------------------------------------------------

type SummaryResponse struct {
	Application string    `json:"application"`
	Cluster     Cluster   `json:"cluster"`
	At          time.Time `json:"at"`
	metrics.Summary
	Warnings []string `json:"warnings"`
	Errors   []string `json:"errors"`
	ThanosUI string   `json:"thanosUI,omitempty"`
}

// summary returns current usage per workload and the app's alerts, from the
// cluster's shared snapshot (a fixed set of queries per cluster every 20s,
// however many applications ask).
func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	ac, ok := s.load(w, r)
	if !ok {
		return
	}
	snap, err := s.Snapshots.Get(r.Context(), ac.cluster.Value)
	if err != nil {
		s.thanosFail(w, "summary", ac, err)
		return
	}
	writeJSON(w, http.StatusOK, SummaryResponse{
		Application: ac.app.Key(), Cluster: ac.cluster, At: snap.At,
		Summary:  metrics.Summarize(snap, ac.scope),
		Warnings: nonNil(snap.Warnings), Errors: nonNil(snap.Errors), ThanosUI: s.ThanosUIURL,
	})
}

// ---- panels --------------------------------------------------------------

type PanelInfo struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Unit        string   `json:"unit"`
	Agg         string   `json:"agg"`
	Refs        []string `json:"refs,omitempty"`
	Impact      bool     `json:"impact,omitempty"`
}

func (s *Server) panels(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.load(w, r); !ok {
		return
	}
	out := []PanelInfo{}
	for _, p := range s.Panels {
		if p.Hidden {
			continue
		}
		pi := PanelInfo{ID: p.ID, Title: p.Title, Description: p.Description, Unit: p.Unit, Agg: aggOf(p), Impact: p.Impact}
		for _, ref := range p.Refs {
			pi.Refs = append(pi.Refs, ref.Name)
		}
		out = append(out, pi)
	}
	writeJSON(w, http.StatusOK, map[string]any{"panels": out, "thanosUI": s.ThanosUIURL})
}

// ---- metrics (chart data) ------------------------------------------------

type Sync struct {
	ID       int64     `json:"id"`
	Revision string    `json:"revision"`
	Started  time.Time `json:"started"`
	Deployed time.Time `json:"deployed"`
}

type MetricsResponse struct {
	Panel    PanelInfo      `json:"panel"`
	Query    string         `json:"query"` // as run, for "open in Thanos"
	Start    int64          `json:"start"`
	End      int64          `json:"end"`
	Step     int64          `json:"step"`
	Lines    []metrics.Line `json:"lines"`
	Refs     []metrics.Line `json:"refs"`
	Syncs    []Sync         `json:"syncs"`
	Warnings []string       `json:"warnings"`
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	ac, ok := s.load(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	panel, ok := s.panel(q.Get("panel"))
	if !ok || panel.Hidden {
		s.fail(w, http.StatusBadRequest, "unknown panel")
		return
	}
	rng, ok := metrics.Ranges[orDefault(q.Get("range"), "1h")]
	if !ok {
		s.fail(w, http.StatusBadRequest, "unknown range")
		return
	}
	now := s.now()
	end := now
	if v := q.Get("end"); v != "" {
		sec, err := strconv.ParseInt(v, 10, 64)
		if err != nil || sec <= 0 {
			s.fail(w, http.StatusBadRequest, "invalid end")
			return
		}
		if t := time.Unix(sec, 0); t.Before(now) {
			end = t
		}
	}
	scope, single, ok := s.selection(w, ac, q.Get("workload"), q.Get("pod"))
	if !ok {
		return
	}
	group := q.Get("group")
	if group != "pod" {
		group = "workload"
	}
	step := metrics.StepFor(rng, chartPoints)
	start := end.Add(-rng).Truncate(step)
	vars := metrics.Vars{Scope: scope, Rate: metrics.RateFor(step), App: ac.app.Metadata.Name}
	resp := MetricsResponse{
		Panel: PanelInfo{ID: panel.ID, Title: panel.Title, Description: panel.Description, Unit: panel.Unit, Agg: aggOf(panel)},
		Query: metrics.Expand(panel.Expr, vars), Start: start.Unix(), End: end.Unix(), Step: int64(step.Seconds()),
		Lines: []metrics.Line{}, Refs: []metrics.Line{}, Syncs: []Sync{}, Warnings: []string{},
	}
	if len(scope.Workloads) > 0 {
		var wg sync.WaitGroup
		var mu sync.Mutex
		var qerr error
		run := func(expr string, done func([]thanos.Series)) {
			defer wg.Done()
			series, warnings, err := s.Thanos.QueryRange(r.Context(), expr, start, end, step)
			mu.Lock()
			defer mu.Unlock()
			resp.Warnings = appendUnique(resp.Warnings, warnings...)
			if err != nil {
				if qerr == nil {
					qerr = err
				}
				return
			}
			done(series)
		}
		wg.Add(1)
		go run(resp.Query, func(series []thanos.Series) {
			resp.Lines = metrics.GroupBy(series, scope.Workloads, group, aggOf(panel))
		})
		// Requests / limits lines make sense against one workload or pod.
		if single {
			for _, ref := range panel.Refs {
				wg.Add(1)
				name := ref.Name
				go run(metrics.Expand(ref.Expr, vars), func(series []thanos.Series) {
					for _, l := range metrics.GroupBy(series, nil, "pod", "sum") {
						if len(l.Points) > 0 {
							l.Name = name
							resp.Refs = append(resp.Refs, l)
						}
					}
				})
			}
		}
		wg.Wait()
		if qerr != nil {
			s.thanosFail(w, "metrics", ac, qerr)
			return
		}
		sort.Slice(resp.Refs, func(i, j int) bool { return resp.Refs[i].Name < resp.Refs[j].Name })
	}
	for _, h := range ac.app.Syncs() {
		if !h.DeployedAt.Before(start) && !h.Started().After(end) {
			resp.Syncs = append(resp.Syncs, Sync{ID: h.ID, Revision: h.Rev(), Started: h.Started(), Deployed: h.DeployedAt})
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// selection narrows the scope to one workload ("Kind/namespace/name") or
// pod ("namespace/name") of the application. single reports whether the
// result is one workload or pod.
func (s *Server) selection(w http.ResponseWriter, ac *appCtx, workload, pod string) (metrics.Scope, bool, bool) {
	scope := ac.scope
	switch {
	case workload != "":
		for _, wl := range scope.Workloads {
			if wl.ID() == workload {
				scope.Workloads = []metrics.Workload{wl}
				scope.Namespaces = []string{wl.Namespace}
				return scope, true, true
			}
		}
		s.fail(w, http.StatusForbidden, "workload does not belong to this application")
		return scope, false, false
	case pod != "":
		ns, name, _ := strings.Cut(pod, "/")
		if _, ok := metrics.Assign(scope.Workloads, ns, name); !ok {
			s.fail(w, http.StatusForbidden, "pod does not belong to this application")
			return scope, false, false
		}
		p, _ := metrics.NewWorkload("Pod", ns, name)
		scope.Workloads = []metrics.Workload{p}
		scope.Namespaces = []string{ns}
		return scope, true, true
	}
	return scope, len(scope.Workloads) == 1, true
}

// ---- alerts --------------------------------------------------------------

type AlertTimeline struct {
	Name      string            `json:"name"`
	Severity  string            `json:"severity,omitempty"`
	Labels    map[string]string `json:"labels"`
	Level     string            `json:"level"`
	Workload  string            `json:"workload,omitempty"`
	Intervals [][2]int64        `json:"intervals"` // firing [from, to], unix seconds
}

type AlertsResponse struct {
	Current  []metrics.AppAlert `json:"current"`
	Timeline []AlertTimeline    `json:"timeline"`
	Start    int64              `json:"start"`
	End      int64              `json:"end"`
	Syncs    []Sync             `json:"syncs"`
	Warnings []string           `json:"warnings"`
}

func (s *Server) alerts(w http.ResponseWriter, r *http.Request) {
	ac, ok := s.load(w, r)
	if !ok {
		return
	}
	rng, ok := metrics.Ranges[orDefault(r.URL.Query().Get("range"), "24h")]
	if !ok {
		s.fail(w, http.StatusBadRequest, "unknown range")
		return
	}
	snap, err := s.Snapshots.Get(r.Context(), ac.cluster.Value)
	if err != nil {
		s.thanosFail(w, "alerts", ac, err)
		return
	}
	if snap.AlertError != nil {
		s.thanosFail(w, "alerts", ac, snap.AlertError)
		return
	}
	end := s.now()
	step := metrics.StepFor(rng, 480)
	start := end.Add(-rng).Truncate(step)
	resp := AlertsResponse{Current: nonNil(metrics.AlertsFor(snap.Alerts, ac.scope)), Timeline: []AlertTimeline{}, Start: start.Unix(), End: end.Unix(), Syncs: []Sync{}, Warnings: nonNil(snap.Warnings)}
	expr := `ALERTS{` + metrics.Join(ac.scope.Matchers(), `alertstate="firing"`) + `}`
	if s.GrafanaAlerts {
		expr = `GRAFANA_ALERTS{` + metrics.Join(ac.scope.Matchers(), `grafana_alertstate="alerting"`) + `} == 1`
	}
	series, warnings, err := s.Thanos.QueryRange(r.Context(), expr, start, end, step)
	if err != nil {
		s.thanosFail(w, "alert history", ac, err)
		return
	}
	resp.Warnings = appendUnique(resp.Warnings, warnings...)
	for _, se := range series {
		if len(se.Points) == 0 {
			continue
		}
		labels := map[string]string{}
		for k, v := range se.Metric {
			if k != "__name__" && k != "alertstate" {
				labels[k] = v
			}
		}
		matched := metrics.AlertsFor([]metrics.Alert{{Name: labels["alertname"], Labels: labels}}, ac.scope)
		if len(matched) == 0 {
			continue
		}
		resp.Timeline = append(resp.Timeline, AlertTimeline{
			Name: labels["alertname"], Severity: labels["severity"], Labels: labels,
			Level: matched[0].Level, Workload: matched[0].Workload, Intervals: intervals(se.Points, step),
		})
	}
	sort.Slice(resp.Timeline, func(i, j int) bool {
		a, b := resp.Timeline[i], resp.Timeline[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Intervals[0][0] < b.Intervals[0][0]
	})
	for _, h := range ac.app.Syncs() {
		if !h.DeployedAt.Before(start) {
			resp.Syncs = append(resp.Syncs, Sync{ID: h.ID, Revision: h.Rev(), Started: h.Started(), Deployed: h.DeployedAt})
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// intervals turns the samples of a firing alert into [from, to] ranges.
func intervals(points [][2]float64, step time.Duration) [][2]int64 {
	out := [][2]int64{}
	gap := int64(step.Seconds() * 1.5)
	for _, p := range points {
		t := int64(p[0])
		if n := len(out); n > 0 && t-out[n-1][1] <= gap {
			out[n-1][1] = t
			continue
		}
		out = append(out, [2]int64{t, t})
	}
	return out
}

// ---- sync impact ---------------------------------------------------------

type ImpactResponse struct {
	Window string               `json:"window"`
	Syncs  []metrics.SyncImpact `json:"syncs"`
}

func (s *Server) impactHandler(w http.ResponseWriter, r *http.Request) {
	ac, ok := s.load(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	windowStr := orDefault(q.Get("window"), "30m")
	window, ok := map[string]time.Duration{"15m": 15 * time.Minute, "30m": 30 * time.Minute, "1h": time.Hour, "3h": 3 * time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour}[windowStr]
	if !ok {
		s.fail(w, http.StatusBadRequest, "unknown window")
		return
	}
	limit := impactSyncs
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
		limit = min(v, maxImpactSyncs)
	}
	history := ac.app.Syncs()
	if len(history) > limit {
		history = history[:limit]
	}
	resp := ImpactResponse{Window: windowStr, Syncs: make([]metrics.SyncImpact, len(history))}
	vars := metrics.Vars{Scope: ac.scope, Rate: 2 * time.Minute, App: ac.app.Metadata.Name}
	now := s.now()
	var wg sync.WaitGroup
	for i, h := range history {
		key := strings.Join([]string{ac.app.Key(), ac.cluster.Value, strconv.FormatInt(h.ID, 10), h.DeployedAt.String(), windowStr}, "|")
		s.mu.Lock()
		cached, hit := s.impact[key]
		s.mu.Unlock()
		if hit {
			resp.Syncs[i] = cached
			continue
		}
		wg.Add(1)
		go func(i int, h argocd.History, key string) {
			defer wg.Done()
			si := metrics.Impact(r.Context(), s.Thanos, s.Panels, vars, h, window, now)
			resp.Syncs[i] = si
			if si.Status == "complete" && !hasErrors(si) {
				s.mu.Lock()
				if s.impact == nil || len(s.impact) > 5000 {
					s.impact = map[string]metrics.SyncImpact{}
				}
				s.impact[key] = si
				s.mu.Unlock()
			}
		}(i, h, key)
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, resp)
}

func hasErrors(si metrics.SyncImpact) bool {
	for _, m := range si.Metrics {
		if m.Error != "" {
			return true
		}
	}
	return false
}

// ---- rightsizing ---------------------------------------------------------

type RightsizingResponse struct {
	Range    string           `json:"range"`
	At       time.Time        `json:"at"`
	Rows     []metrics.Sizing `json:"rows"`
	Warnings []string         `json:"warnings"`
}

func (s *Server) rightsizing(w http.ResponseWriter, r *http.Request) {
	ac, ok := s.load(w, r)
	if !ok {
		return
	}
	rangeStr := orDefault(r.URL.Query().Get("range"), "7d")
	rng, ok := map[string]time.Duration{"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "14d": 14 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}[rangeStr]
	if !ok {
		s.fail(w, http.StatusBadRequest, "unknown range")
		return
	}
	// Workload names are part of the key: a renamed workload is a new scope.
	ids := make([]string, len(ac.scope.Workloads))
	for i, wl := range ac.scope.Workloads {
		ids[i] = wl.ID()
	}
	key := ac.app.Key() + "|" + ac.cluster.Value + "|" + rangeStr + "|" + strings.Join(ids, ",")
	s.mu.Lock()
	e, hit := s.sizing[key]
	s.mu.Unlock()
	if hit && s.now().Sub(e.at) < sizingTTL {
		writeJSON(w, http.StatusOK, e.resp)
		return
	}
	resp := RightsizingResponse{Range: rangeStr, At: s.now(), Rows: []metrics.Sizing{}, Warnings: []string{}}
	if len(ac.scope.Workloads) > 0 {
		rows, warnings, err := metrics.Rightsize(r.Context(), s.Thanos, ac.scope, rng, resp.At)
		if err != nil {
			s.thanosFail(w, "rightsizing", ac, err)
			return
		}
		resp.Rows, resp.Warnings = rows, nonNil(warnings)
	}
	s.mu.Lock()
	if s.sizing == nil || len(s.sizing) > 2000 {
		s.sizing = map[string]sizingEntry{}
	}
	s.sizing[key] = sizingEntry{at: resp.At, resp: resp}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}

// ---- Thanos status -------------------------------------------------------

type StoreInfo struct {
	Type      string              `json:"type"` // sidecar, store, rule, receive, query, ...
	Name      string              `json:"name"`
	LastCheck string              `json:"lastCheck,omitempty"`
	LastError string              `json:"lastError,omitempty"`
	LabelSets []map[string]string `json:"labelSets"`
	MinTime   int64               `json:"minTime"` // unix ms
	MaxTime   int64               `json:"maxTime"`
}

type ThanosResponse struct {
	Cluster      Cluster     `json:"cluster"`
	ClusterLabel string      `json:"clusterLabel"`
	LabelValues  []string    `json:"labelValues"` // values of the cluster label Thanos knows
	Found        bool        `json:"found"`       // the app's cluster is among them
	Stores       []StoreInfo `json:"stores"`
	StoresAPI    bool        `json:"storesApi"` // false on plain Prometheus
	StoresError  string      `json:"storesError,omitempty"`
	ThanosUI     string      `json:"thanosUI,omitempty"`
}

// thanosStatus describes the Thanos setup: which clusters it has data for and
// the health and time coverage of its store endpoints. This is
// infrastructure metadata, the same for every application, not workload data.
func (s *Server) thanosStatus(w http.ResponseWriter, r *http.Request) {
	ac, ok := s.load(w, r)
	if !ok {
		return
	}
	resp := ThanosResponse{Cluster: ac.cluster, ClusterLabel: s.Clusters.Label, LabelValues: []string{}, Stores: []StoreInfo{}, ThanosUI: s.ThanosUIURL}
	ctx := r.Context()
	if s.Clusters.Label != "" {
		var values []string
		if _, err := s.Thanos.Get(ctx, "/api/v1/label/"+url.PathEscape(s.Clusters.Label)+"/values", nil, &values); err != nil {
			s.thanosFail(w, "label values", ac, err)
			return
		}
		sort.Strings(values)
		resp.LabelValues = values
		for _, v := range values {
			resp.Found = resp.Found || v == ac.cluster.Value
		}
	} else {
		resp.Found = true
	}
	var stores map[string][]struct {
		Name      string              `json:"name"`
		LastCheck string              `json:"lastCheck"`
		LastError *string             `json:"lastError"`
		LabelSets []map[string]string `json:"labelSets"`
		MinTime   int64               `json:"minTime"`
		MaxTime   int64               `json:"maxTime"`
	}
	_, err := s.Thanos.Get(ctx, "/api/v1/stores", nil, &stores)
	switch {
	case errors.Is(err, thanos.ErrNotFound):
		resp.StoresError = "the query API has no /api/v1/stores endpoint (not Thanos Query, or behind a frontend that does not forward it)"
	case err != nil:
		resp.StoresError = err.Error()
	default:
		resp.StoresAPI = true
		for typ, list := range stores {
			for _, st := range list {
				info := StoreInfo{Type: typ, Name: st.Name, LastCheck: st.LastCheck, LabelSets: st.LabelSets, MinTime: st.MinTime, MaxTime: st.MaxTime}
				if st.LastError != nil {
					info.LastError = *st.LastError
				}
				if info.LabelSets == nil {
					info.LabelSets = []map[string]string{}
				}
				resp.Stores = append(resp.Stores, info)
			}
		}
		sort.Slice(resp.Stores, func(i, j int) bool {
			if resp.Stores[i].Type != resp.Stores[j].Type {
				return resp.Stores[i].Type < resp.Stores[j].Type
			}
			return resp.Stores[i].Name < resp.Stores[j].Name
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---- helpers -------------------------------------------------------------

func (s *Server) panel(id string) (metrics.Panel, bool) {
	for _, p := range s.Panels {
		if p.ID == id {
			return p, true
		}
	}
	return metrics.Panel{}, false
}

func aggOf(p metrics.Panel) string {
	if p.Agg == "" {
		return "sum"
	}
	return p.Agg
}

// thanosFail reports a failed Thanos query. Query errors (bad PromQL in a
// custom panel, timeouts) are shown: they carry no workload data and tell
// the admin what to fix.
func (s *Server) thanosFail(w http.ResponseWriter, what string, ac *appCtx, err error) {
	s.Log.Error("thanos query", "what", what, "app", ac.app.Key(), "cluster", ac.cluster.Value, "err", err)
	msg := err.Error()
	if errors.Is(err, thanos.ErrNotFound) {
		msg = "the Thanos query API was not found at THANOS_URL"
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	s.fail(w, http.StatusBadGateway, "Thanos: "+msg)
}

func (s *Server) fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func appendUnique(list []string, add ...string) []string {
	for _, a := range add {
		found := false
		for _, l := range list {
			if l == a {
				found = true
				break
			}
		}
		if !found {
			list = append(list, a)
		}
	}
	return list
}
