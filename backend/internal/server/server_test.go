package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/argocd"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/kube"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/metrics"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

// fakeKube serves canned JSON per API path; unknown paths are 404.
type fakeKube map[string]string

func (f fakeKube) Get(_ context.Context, path string, out any) error {
	body, ok := f[path]
	if !ok {
		return kube.ErrNotFound
	}
	return json.Unmarshal([]byte(body), out)
}

// fakeThanos answers by the first rule whose substring the query contains,
// and records every query.
type fakeThanos struct {
	mu      sync.Mutex
	queries []string
	instant []rule
	ranges  []rangeRule
	get     map[string]string
	fail    string
}

type rule struct {
	contains string
	samples  []thanos.Sample
}

type rangeRule struct {
	contains string
	series   []thanos.Series
}

func (f *fakeThanos) Query(_ context.Context, expr string, _ time.Time) ([]thanos.Sample, []string, error) {
	f.mu.Lock()
	f.queries = append(f.queries, expr)
	f.mu.Unlock()
	if f.fail != "" && strings.Contains(expr, f.fail) {
		return nil, nil, errors.New("metrics source unavailable")
	}
	for _, r := range f.instant {
		if strings.Contains(expr, r.contains) {
			return r.samples, nil, nil
		}
	}
	return nil, nil, nil
}

func (f *fakeThanos) QueryRange(_ context.Context, expr string, _, _ time.Time, _ time.Duration) ([]thanos.Series, []string, error) {
	f.mu.Lock()
	f.queries = append(f.queries, expr)
	f.mu.Unlock()
	for _, r := range f.ranges {
		if strings.Contains(expr, r.contains) {
			return r.series, []string{"partial response"}, nil
		}
	}
	return nil, nil, nil
}

func (f *fakeThanos) Get(_ context.Context, path string, _ url.Values, out any) ([]string, error) {
	body, ok := f.get[path]
	if !ok {
		return nil, thanos.ErrNotFound
	}
	return nil, json.Unmarshal([]byte(body), out)
}

const appJSON = `{
  "metadata": {"name": "shop", "namespace": "argocd"},
  "spec": {"destination": {"server": "https://kubernetes.default.svc", "namespace": "shop"}},
  "status": {
    "resources": [
      {"group": "apps", "kind": "Deployment", "namespace": "shop", "name": "web"},
      {"group": "apps", "kind": "StatefulSet", "namespace": "shop", "name": "db"},
      {"group": "", "kind": "Service", "namespace": "shop", "name": "web"}
    ],
    "history": [
      {"id": 1, "revision": "aaa", "deployedAt": "2026-12-11T09:00:00Z", "deployStartedAt": "2026-12-11T08:59:00Z"},
      {"id": 2, "revision": "bbb", "deployedAt": "2026-12-11T11:00:00Z", "deployStartedAt": "2026-12-11T10:59:30Z", "initiatedBy": {"username": "admin"}}
    ]
  }
}`

const remoteAppJSON = `{
  "metadata": {"name": "edge", "namespace": "argocd"},
  "spec": {"destination": {"server": "https://10.0.0.9:6443", "namespace": "edge"}}
}`

var now = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

func sample(v float64, kv ...string) thanos.Sample {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return thanos.Sample{Metric: m, Value: v}
}

func newTestServer(th *fakeThanos) *Server {
	return &Server{
		Kube: fakeKube{
			"/apis/argoproj.io/v1alpha1/namespaces/argocd/applications/shop": appJSON,
			"/apis/argoproj.io/v1alpha1/namespaces/argocd/applications/edge": remoteAppJSON,
		},
		Thanos: th,
		Clusters: ClusterMap{
			Label: "cluster", LocalURLs: ParseList(InClusterURL), LocalNames: ParseList(InClusterName), LocalName: InClusterName,
			Values: map[string]string{"in-cluster": "prod-eu"},
		},
		Panels:    metrics.DefaultPanels(),
		Snapshots: &metrics.Snapshots{Q: th, ClusterLabel: "cluster", Now: func() time.Time { return now }},
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:       func() time.Time { return now },
	}
}

func get(t *testing.T, s *Server, target, app string, out any) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if app != "" {
		req.Header.Set(headerApp, app)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: %v: %s", target, err, rec.Body.String())
		}
	}
	return rec.Code
}

func TestSummary(t *testing.T) {
	th := &fakeThanos{instant: []rule{
		{"container_cpu_usage_seconds_total", []thanos.Sample{
			sample(0.2, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa"),
			sample(0.3, "namespace", "shop", "pod", "web-5d4f7c9b8-bbbbb"),
			sample(0.5, "namespace", "shop", "pod", "db-0"),
			sample(9, "namespace", "other", "pod", "web-5d4f7c9b8-aaaaa"), // another app's namespace
		}},
		{"kube_pod_status_ready", []thanos.Sample{sample(1, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa")}},
		{"ALERTS_FOR_STATE", nil},
		{"ALERTS{", []thanos.Sample{
			sample(1, "alertname", "KubePodCrashLooping", "alertstate", "firing", "namespace", "shop", "pod", "db-0", "severity", "warning"),
			sample(1, "alertname", "KubeDeploymentReplicasMismatch", "alertstate", "pending", "namespace", "shop", "deployment", "web"),
			sample(1, "alertname", "KubeQuotaAlmostFull", "alertstate", "firing", "namespace", "shop"),
			sample(1, "alertname", "Other", "alertstate", "firing", "namespace", "shop", "pod", "unrelated-0"),
			sample(1, "alertname", "Elsewhere", "alertstate", "firing", "namespace", "other"),
		}},
	}, get: map[string]string{"/api/v1/alerts": `{"alerts":[{"labels":{"alertname":"KubePodCrashLooping","pod":"db-0"},"annotations":{"summary":"crash looping","runbook_url":"javascript:alert(1)"}}]}`}}
	s := newTestServer(th)
	var resp SummaryResponse
	if code := get(t, s, "/api/v1/summary", "argocd:shop", &resp); code != 200 {
		t.Fatalf("status %d", code)
	}
	if resp.Cluster.Value != "prod-eu" || resp.Cluster.Name != "in-cluster" {
		t.Errorf("cluster = %+v", resp.Cluster)
	}
	if resp.Totals.Pods != 3 || resp.Totals.Ready != 1 || resp.Totals.CPU < 0.999 || resp.Totals.CPU > 1.001 {
		t.Errorf("totals = %+v", resp.Totals)
	}
	if len(resp.Workloads) != 2 {
		t.Fatalf("workloads = %+v", resp.Workloads)
	}
	if len(resp.Alerts) != 3 {
		t.Fatalf("alerts = %+v", resp.Alerts)
	}
	levels := map[string]string{}
	for _, a := range resp.Alerts {
		levels[a.Name] = a.Level
		if a.Name == "KubePodCrashLooping" && (a.Summary != "crash looping" || a.RunbookURL != "" || a.Workload != "StatefulSet/shop/db") {
			t.Errorf("crashloop alert = %+v", a)
		}
	}
	if levels["KubePodCrashLooping"] != "pod" || levels["KubeDeploymentReplicasMismatch"] != "workload" || levels["KubeQuotaAlmostFull"] != "namespace" {
		t.Errorf("levels = %v", levels)
	}
	if resp.Totals.Alerts != 2 {
		t.Errorf("firing = %d", resp.Totals.Alerts)
	}
	for _, q := range th.queries {
		if strings.Contains(q, "{") && !strings.Contains(q, `cluster="prod-eu"`) {
			t.Errorf("query without cluster matcher: %s", q)
		}
	}

	// Second request within the TTL: served from the snapshot.
	n := len(th.queries)
	get(t, s, "/api/v1/summary", "argocd:shop", &resp)
	if len(th.queries) != n {
		t.Errorf("snapshot not cached: %d new queries", len(th.queries)-n)
	}
}

func TestOTelGrafanaQueriesAndResults(t *testing.T) {
	th := &fakeThanos{
		instant: []rule{
			{"kube_pod_status_ready", []thanos.Sample{sample(1, "k8s_namespace_name", "shop", "k8s_pod_name", "web-5d4f7c9b8-aaaaa")}},
			{"GRAFANA_ALERTS", []thanos.Sample{
				sample(1, "alertname", "Firing", "grafana_alertstate", "alerting", "alertstate", "firing", "k8s_namespace_name", "shop", "k8s_pod_name", "web-5d4f7c9b8-aaaaa"),
				sample(1, "alertname", "Pending", "grafana_alertstate", "pending", "alertstate", "firing", "k8s_namespace_name", "shop", "k8s_deployment_name", "web"),
			}},
		},
		ranges: []rangeRule{
			{"container_cpu_usage_seconds_total", []thanos.Series{{Metric: map[string]string{"k8s_namespace_name": "shop", "k8s_pod_name": "web-5d4f7c9b8-aaaaa"}, Points: [][2]float64{{1, 0.1}}}}},
			{"GRAFANA_ALERTS", []thanos.Series{{Metric: map[string]string{"alertname": "Firing", "k8s_namespace_name": "shop", "k8s_pod_name": "web-5d4f7c9b8-aaaaa"}, Points: [][2]float64{{1, 1}}}}},
		},
	}
	labels, err := metrics.LabelsFor("otel")
	if err != nil {
		t.Fatal(err)
	}
	panels, err := metrics.LoadPanelsFor("", labels, true)
	if err != nil {
		t.Fatal(err)
	}
	s := newTestServer(th)
	s.Clusters.Label = "k8s_cluster_name"
	s.Labels, s.GrafanaAlerts, s.Panels = labels, true, panels
	s.Thanos = metrics.WithLabels(th, labels)
	s.Snapshots = &metrics.Snapshots{Q: s.Thanos, ClusterLabel: s.Clusters.Label, Labels: labels, GrafanaAlerts: true, Now: func() time.Time { return now }}

	var summary SummaryResponse
	if code := get(t, s, "/api/v1/summary", "argocd:shop", &summary); code != 200 {
		t.Fatalf("summary status %d", code)
	}
	if summary.Totals.Ready != 1 || summary.Totals.Alerts != 1 || len(summary.Alerts) != 2 {
		t.Fatalf("summary %+v", summary)
	}
	for _, a := range summary.Alerts {
		if a.Name == "Pending" && (a.State != "pending" || a.Workload != "Deployment/shop/web") {
			t.Fatalf("pending alert %+v", a)
		}
	}
	var chart MetricsResponse
	if code := get(t, s, "/api/v1/metrics?panel=cpu", "argocd:shop", &chart); code != 200 || len(chart.Lines) != 1 || chart.Lines[0].Name != "Deployment/web" {
		t.Fatalf("chart status %d, response %+v", code, chart)
	}
	var alerts AlertsResponse
	if code := get(t, s, "/api/v1/alerts", "argocd:shop", &alerts); code != 200 || len(alerts.Timeline) != 1 || alerts.Timeline[0].Workload != "Deployment/shop/web" {
		t.Fatalf("alerts status %d, response %+v", code, alerts)
	}
	var snapshotAlert, historyAlert, chartExecuted bool
	for _, q := range th.queries {
		if q == chart.Query {
			chartExecuted = true
		}
		if strings.Contains(q, "GRAFANA_ALERTS") && strings.Contains(q, `grafana_alertstate=~"alerting|pending"`) && strings.Contains(q, "== 1") {
			snapshotAlert = true
		}
		if strings.Contains(q, "GRAFANA_ALERTS") && strings.Contains(q, `grafana_alertstate="alerting"`) && strings.Contains(q, "== 1") && strings.Contains(q, `k8s_namespace_name=~"shop"`) {
			historyAlert = true
		}
		if strings.Contains(q, "ALERTS_FOR_STATE") {
			t.Errorf("unexpected Prometheus alert metadata query: %s", q)
		}
	}
	if !snapshotAlert || !historyAlert || !chartExecuted || !strings.Contains(chart.Query, `k8s_cluster_name="prod-eu",k8s_namespace_name=~"shop",k8s_pod_name=~`) {
		t.Fatalf("snapshot=%t history=%t chart=%s queries=%v", snapshotAlert, historyAlert, chart.Query, th.queries)
	}
}

func TestAlertQueryFailureIsNotReportedAsEmpty(t *testing.T) {
	th := &fakeThanos{fail: "GRAFANA_ALERTS"}
	s := newTestServer(th)
	s.GrafanaAlerts = true
	s.Snapshots.GrafanaAlerts = true
	if code := get(t, s, "/api/v1/alerts", "argocd:shop", nil); code != http.StatusBadGateway {
		t.Fatalf("status %d, want bad gateway", code)
	}
}

func TestMetrics(t *testing.T) {
	th := &fakeThanos{ranges: []rangeRule{
		{"container_cpu_usage_seconds_total", []thanos.Series{
			{Metric: map[string]string{"namespace": "shop", "pod": "web-5d4f7c9b8-aaaaa"}, Points: [][2]float64{{1, 0.1}, {2, 0.2}}},
			{Metric: map[string]string{"namespace": "shop", "pod": "web-5d4f7c9b8-bbbbb"}, Points: [][2]float64{{1, 0.1}, {2, 0.2}}},
		}},
		{"kube_pod_container_resource_requests", []thanos.Series{{Metric: map[string]string{}, Points: [][2]float64{{1, 0.5}}}}},
	}}
	s := newTestServer(th)
	var resp MetricsResponse
	if code := get(t, s, "/api/v1/metrics?panel=cpu&range=6h", "argocd:shop", &resp); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(resp.Lines) != 1 || resp.Lines[0].Name != "Deployment/web" || resp.Lines[0].Points[1][1] != 0.4 {
		t.Errorf("lines = %+v", resp.Lines)
	}
	if len(resp.Refs) != 0 {
		t.Errorf("no reference lines for two workloads: %+v", resp.Refs)
	}
	if len(resp.Syncs) != 2 || len(resp.Warnings) != 1 {
		t.Errorf("syncs = %+v warnings = %v", resp.Syncs, resp.Warnings)
	}
	if !strings.Contains(resp.Query, `cluster="prod-eu",namespace=~"shop",pod=~"`) {
		t.Errorf("query = %s", resp.Query)
	}

	if code := get(t, s, "/api/v1/metrics?panel=cpu&workload=Deployment/shop/web&group=pod", "argocd:shop", &resp); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(resp.Lines) != 2 || len(resp.Refs) != 1 || resp.Refs[0].Name != "requests" {
		t.Errorf("one workload: lines = %d refs = %+v", len(resp.Lines), resp.Refs)
	}

	cases := map[string]int{
		"/api/v1/metrics?panel=nope":                                        400,
		"/api/v1/metrics?panel=alerts":                                      400, // hidden
		"/api/v1/metrics?panel=cpu&range=5y":                                400,
		"/api/v1/metrics?panel=cpu&workload=Deployment/kube-system/coredns": 403,
		"/api/v1/metrics?panel=cpu&pod=kube-system/coredns-abc":             403,
		"/api/v1/metrics?panel=cpu&pod=shop/db-0":                           200,
	}
	for target, want := range cases {
		if code := get(t, s, target, "argocd:shop", nil); code != want {
			t.Errorf("%s: status %d, want %d", target, code, want)
		}
	}
}

func TestRequestValidation(t *testing.T) {
	s := newTestServer(&fakeThanos{})
	if code := get(t, s, "/api/v1/summary", "", nil); code != 400 {
		t.Errorf("no header: %d", code)
	}
	if code := get(t, s, "/api/v1/summary", "argocd:missing", nil); code != 404 {
		t.Errorf("missing app: %d", code)
	}
	var body errorBody
	if code := get(t, s, "/api/v1/summary", "argocd:edge", &body); code != 501 || !strings.Contains(body.Error, "CLUSTERS") {
		t.Errorf("unmapped remote cluster: %d %s", code, body.Error)
	}
	s.Clusters.Values["https://10.0.0.9:6443"] = "edge-1"
	if code := get(t, s, "/api/v1/summary", "argocd:edge", nil); code != 200 {
		t.Errorf("mapped remote cluster: %d", code)
	}
	s.Clusters.Label = ""
	if code := get(t, s, "/api/v1/summary", "argocd:edge", nil); code != 501 {
		t.Errorf("remote without cluster label: %d", code)
	}
}

func TestImpact(t *testing.T) {
	th := &fakeThanos{instant: []rule{{"container_memory_working_set_bytes", []thanos.Sample{sample(100 << 20)}}}}
	s := newTestServer(th)
	var resp ImpactResponse
	if code := get(t, s, "/api/v1/impact?window=30m", "argocd:shop", &resp); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(resp.Syncs) != 2 || resp.Syncs[0].ID != 2 || resp.Syncs[0].InitiatedBy != "admin" {
		t.Fatalf("syncs = %+v", resp.Syncs)
	}
	// Sync 2 finished at 11:00; after window 11:02-11:32 is complete at 12:00.
	if resp.Syncs[0].Status != "complete" {
		t.Errorf("status = %s", resp.Syncs[0].Status)
	}
	for _, m := range resp.Syncs[0].Metrics {
		if m.Panel == "memory" && m.Verdict != "same" {
			t.Errorf("memory = %+v", m)
		}
	}
	n := len(th.queries)
	get(t, s, "/api/v1/impact?window=30m", "argocd:shop", &resp)
	if len(th.queries) != n {
		t.Errorf("complete comparisons must be cached")
	}
	if code := get(t, s, "/api/v1/impact?window=2y", "argocd:shop", nil); code != 400 {
		t.Errorf("bad window: %d", code)
	}

	s.Now = func() time.Time { return time.Date(2026, 12, 11, 11, 10, 0, 0, time.UTC) }
	resp = ImpactResponse{}
	get(t, s, "/api/v1/impact?window=1h", "argocd:shop", &resp)
	if resp.Syncs[0].Status != "collecting" {
		t.Errorf("status = %s", resp.Syncs[0].Status)
	}
}

func TestThanosStatus(t *testing.T) {
	th := &fakeThanos{get: map[string]string{
		"/api/v1/label/cluster/values": `["edge-1","prod-eu"]`,
		"/api/v1/stores":               `{"sidecar":[{"name":"10.0.0.1:10901","lastError":null,"labelSets":[{"cluster":"prod-eu"}],"minTime":1,"maxTime":2}],"store":[{"name":"store:10901","lastError":"connection refused","minTime":0,"maxTime":0}]}`,
	}}
	s := newTestServer(th)
	var resp ThanosResponse
	if code := get(t, s, "/api/v1/thanos", "argocd:shop", &resp); code != 200 {
		t.Fatalf("status %d", code)
	}
	if !resp.Found || !resp.StoresAPI || len(resp.Stores) != 2 || resp.Stores[1].LastError != "connection refused" {
		t.Errorf("resp = %+v", resp)
	}
	delete(th.get, "/api/v1/stores")
	resp = ThanosResponse{}
	get(t, s, "/api/v1/thanos", "argocd:shop", &resp)
	if resp.StoresAPI || resp.StoresError == "" {
		t.Errorf("plain Prometheus: %+v", resp)
	}
}

func TestClusterMap(t *testing.T) {
	m := ClusterMap{Label: "cluster", LocalURLs: ParseList(InClusterURL), LocalNames: ParseList(InClusterName), LocalName: InClusterName, Values: map[string]string{}}
	c, err := m.Resolve(argocd.Destination{Name: "edge-demo"})
	if err != nil || c.Value != "edge-demo" {
		t.Errorf("by name: %+v %v", c, err)
	}
	c, err = m.Resolve(argocd.Destination{Server: InClusterURL})
	if err != nil || c.Name != "in-cluster" || c.Value != "in-cluster" {
		t.Errorf("local: %+v %v", c, err)
	}
	mp, err := ParseMap("https://1.2.3.4:6443=prod, edge=edge-1")
	if err != nil || mp["https://1.2.3.4:6443"] != "prod" || mp["edge"] != "edge-1" {
		t.Errorf("ParseMap = %v %v", mp, err)
	}
	if _, err := ParseMap("broken"); err == nil {
		t.Error("ParseMap must reject entries without =")
	}
}

func TestRightsizing(t *testing.T) {
	th := &fakeThanos{instant: []rule{
		{"quantile_over_time(0.95, (sum by (namespace, pod, container) (rate(container_cpu", []thanos.Sample{sample(0.05, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa", "container", "app")}},
		{"max_over_time((sum by (namespace, pod, container) (rate(container_cpu", []thanos.Sample{sample(0.1, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa", "container", "app")}},
		{"quantile_over_time(0.95, (sum by (namespace, pod, container) (container_memory", []thanos.Sample{sample(100<<20, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa", "container", "app")}},
		{"max_over_time((sum by (namespace, pod, container) (container_memory", []thanos.Sample{sample(120<<20, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa", "container", "app")}},
		{`kube_pod_container_resource_requests{cluster="prod-eu",namespace=~"shop",pod=~"db-[0-9]+|web-[a-z0-9]{5,10}-[a-z0-9]{5}",resource="cpu"}`, []thanos.Sample{sample(1, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa", "container", "app")}},
		{`kube_pod_container_resource_limits{cluster="prod-eu",namespace=~"shop",pod=~"db-[0-9]+|web-[a-z0-9]{5,10}-[a-z0-9]{5}",resource="memory"}`, []thanos.Sample{sample(256<<20, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa", "container", "app")}},
	}}
	s := newTestServer(th)
	var resp RightsizingResponse
	if code := get(t, s, "/api/v1/rightsizing?range=7d", "argocd:shop", &resp); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(resp.Rows) != 1 {
		t.Fatalf("rows = %+v", resp.Rows)
	}
	r := resp.Rows[0]
	if r.CPUVerdict != "over" || r.MemVerdict != "missing" || r.Pods != 1 || r.CPUSavings < 0.9 {
		t.Errorf("row = %+v", r)
	}
	if r.RecCPURequest < 0.0599 || r.RecCPURequest > 0.0601 {
		t.Errorf("recommended cpu = %v", r.RecCPURequest)
	}
	// A 120Mi peak against a 130Mi limit is above 90%.
	th.instant[5].samples = []thanos.Sample{sample(130<<20, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa", "container", "app")}
	th.instant = append(th.instant, rule{`kube_pod_container_resource_requests{cluster="prod-eu",namespace=~"shop",pod=~"db-[0-9]+|web-[a-z0-9]{5,10}-[a-z0-9]{5}",resource="memory"}`, []thanos.Sample{sample(64<<20, "namespace", "shop", "pod", "web-5d4f7c9b8-aaaaa", "container", "app")}})
	s.sizing = nil
	get(t, s, "/api/v1/rightsizing?range=7d", "argocd:shop", &resp)
	if resp.Rows[0].MemVerdict != "oom-risk" {
		t.Errorf("mem verdict = %s", resp.Rows[0].MemVerdict)
	}
}
