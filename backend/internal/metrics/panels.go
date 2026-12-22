package metrics

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"strings"
	"time"
)

// Panel is a chart: one PromQL expression returning one series per pod. The
// backend fills in the placeholders. Every selector in a trusted custom panel
// must use $scope to stay within the application's cluster and namespaces:
//
//	$scope   cluster and namespace matchers, e.g. cluster="prod",namespace=~"shop"
//	$pods    pods of the application's workloads (or the selected one)
//	$rate    rate() window suited to the step, e.g. 2m
//	$window  impact window (sync impact only), e.g. 30m
//	$app     application name
type Panel struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	// cores, bytes, Bps (bytes/s), reqps, seconds, percent (0..1), count
	Unit string `json:"unit"`
	Expr string `json:"expr"`
	// How pod series combine into a workload series and an application value:
	// sum (usage, rates), max (latencies, ratios) or avg.
	Agg  string `json:"agg"`
	Refs []Ref  `json:"refs,omitempty"`
	// Sync impact: compare before / after each sync. Better says which
	// direction is an improvement ("lower", "higher"; empty: neither).
	Impact     bool   `json:"impact,omitempty"`
	Better     string `json:"better,omitempty"`
	ImpactExpr string `json:"impactExpr,omitempty"` // instead of avg_over_time(<agg>(expr)[$window:])
	Hidden     bool   `json:"hidden,omitempty"`     // impact only, not charted
}

// Ref is a reference line (requests, limits), shown for one workload or pod.
type Ref struct {
	Name string `json:"name"`
	Expr string `json:"expr"`
}

const container = `container!="",container!="POD"`

// perPod sums a cAdvisor metric per pod over its containers. Pods whose
// runtime reports no container-level series (e.g. cri-dockerd on cgroup v2,
// where only the pod cgroup has a series) fall back to the pod cgroup.
func perPod(f func(sel string) string) string {
	return "(sum by (namespace, pod) (" + f(container) + ")\n  or sum by (namespace, pod) (" + f(`container=""`) + "))"
}

// DefaultPanels work with cAdvisor (kubelet) and kube-state-metrics, as
// kube-prometheus-stack scrapes them.
func DefaultPanels() []Panel {
	return []Panel{
		{
			ID: "cpu", Title: "CPU usage", Unit: "cores", Agg: "sum", Impact: true, Better: "lower",
			Expr: perPod(func(c string) string { return `rate(container_cpu_usage_seconds_total{$scope,$pods,` + c + `}[$rate])` }),
			Refs: []Ref{
				{Name: "requests", Expr: `sum(kube_pod_container_resource_requests{$scope,$pods,resource="cpu"})`},
				{Name: "limits", Expr: `sum(kube_pod_container_resource_limits{$scope,$pods,resource="cpu"})`},
			},
		},
		{
			ID: "memory", Title: "Memory (working set)", Unit: "bytes", Agg: "sum", Impact: true, Better: "lower",
			Expr: perPod(func(c string) string { return `container_memory_working_set_bytes{$scope,$pods,` + c + `}` }),
			Refs: []Ref{
				{Name: "requests", Expr: `sum(kube_pod_container_resource_requests{$scope,$pods,resource="memory"})`},
				{Name: "limits", Expr: `sum(kube_pod_container_resource_limits{$scope,$pods,resource="memory"})`},
			},
		},
		{
			ID: "throttling", Title: "CPU throttling", Unit: "percent", Agg: "max", Impact: true, Better: "lower",
			Description: "Share of CFS periods in which the container was throttled by its CPU limit.",
			Expr: perPod(func(c string) string {
				return `rate(container_cpu_cfs_throttled_periods_total{$scope,$pods,` + c + `}[$rate])`
			}) +
				"\n  / " + perPod(func(c string) string { return `rate(container_cpu_cfs_periods_total{$scope,$pods,` + c + `}[$rate])` }),
		},
		{
			ID: "restarts", Title: "Container restarts", Unit: "count", Agg: "sum", Impact: true, Better: "lower",
			Expr:       `sum by (namespace, pod) (increase(kube_pod_container_status_restarts_total{$scope,$pods}[$rate]))`,
			ImpactExpr: `sum(increase(kube_pod_container_status_restarts_total{$scope,$pods}[$window]))`,
		},
		{
			ID: "net-in", Title: "Network received", Unit: "Bps", Agg: "sum",
			Expr: `sum by (namespace, pod) (rate(container_network_receive_bytes_total{$scope,$pods}[$rate]))`,
		},
		{
			ID: "net-out", Title: "Network sent", Unit: "Bps", Agg: "sum",
			Expr: `sum by (namespace, pod) (rate(container_network_transmit_bytes_total{$scope,$pods}[$rate]))`,
		},
		{
			ID: "alerts", Title: "Firing alerts", Unit: "count", Impact: true, Better: "lower", Hidden: true,
			ImpactExpr: `count(max_over_time(ALERTS{$scope,alertstate="firing"}[$window])) or vector(0)`,
		},
	}
}

// PanelsFile is the format of PANELS_FILE (JSON, usually from a ConfigMap).
type PanelsFile struct {
	// Drop the built-in panels instead of adding to them.
	ReplaceDefaults bool    `json:"replaceDefaults"`
	Panels          []Panel `json:"panels"`
}

var panelID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)

// LoadPanels returns the built-in panels plus those of the file, if any.
func LoadPanels(path string) ([]Panel, error) {
	return LoadPanelsFor(path, Labels{}, false)
}

func LoadPanelsFor(path string, labels Labels, grafanaAlerts bool) ([]Panel, error) {
	panels := DefaultPanels()
	for i := range panels {
		panels[i].Expr = labels.RewriteBuiltIn(panels[i].Expr)
		panels[i].ImpactExpr = labels.RewriteBuiltIn(panels[i].ImpactExpr)
		for j := range panels[i].Refs {
			panels[i].Refs[j].Expr = labels.RewriteBuiltIn(panels[i].Refs[j].Expr)
		}
		if grafanaAlerts && panels[i].ID == "alerts" {
			panels[i].ImpactExpr = `count(max_over_time((GRAFANA_ALERTS{$scope,grafana_alertstate="alerting"} == 1)[$window:]))`
		}
	}
	if path == "" {
		return panels, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return panels, nil
		}
		return nil, err
	}
	var f PanelsFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.ReplaceDefaults {
		panels = nil
	}
	seen := map[string]int{}
	for i, p := range panels {
		seen[p.ID] = i
	}
	for _, p := range f.Panels {
		if err := validate(p); err != nil {
			return nil, fmt.Errorf("%s: panel %q: %w", path, p.ID, err)
		}
		if i, ok := seen[p.ID]; ok {
			panels[i] = p // same id: replaces the built-in panel
			continue
		}
		seen[p.ID] = len(panels)
		panels = append(panels, p)
	}
	return panels, nil
}

func validate(p Panel) error {
	if !panelID.MatchString(p.ID) {
		return fmt.Errorf("id must match %s", panelID)
	}
	if p.Expr == "" && !p.Hidden {
		return fmt.Errorf("expr is required")
	}
	for _, e := range append([]string{p.Expr, p.ImpactExpr}, refExprs(p)...) {
		if e != "" && !strings.Contains(e, "$scope") {
			return fmt.Errorf("every expression must use $scope, so it stays within the application's cluster and namespaces")
		}
	}
	switch p.Agg {
	case "", "sum", "max", "avg":
	default:
		return fmt.Errorf("agg must be sum, max or avg")
	}
	switch p.Better {
	case "", "lower", "higher":
	default:
		return fmt.Errorf("better must be lower or higher")
	}
	return nil
}

func refExprs(p Panel) []string {
	out := make([]string, len(p.Refs))
	for i, r := range p.Refs {
		out[i] = r.Expr
	}
	return out
}

// Vars are the placeholder values of one query.
type Vars struct {
	Scope  Scope
	Rate   time.Duration
	Window time.Duration
	App    string
}

// Expand fills in the placeholders.
func Expand(expr string, v Vars) string {
	return strings.NewReplacer(
		"$scope", v.Scope.Matchers(),
		"$pods", v.Scope.PodMatcher(),
		"$rate", PromDuration(v.Rate),
		"$window", PromDuration(v.Window),
		"$app", v.App,
	).Replace(expr)
}

// ImpactExpr is the panel's value over a window ending at the query time.
func (p Panel) ImpactQuery(v Vars) string {
	if p.ImpactExpr != "" {
		return Expand(p.ImpactExpr, v)
	}
	agg := p.Agg
	if agg == "" {
		agg = "sum"
	}
	res := v.Window / 30
	if res < 30*time.Second {
		res = 30 * time.Second
	}
	return fmt.Sprintf("avg_over_time((%s(%s))[%s:%s])", agg, Expand(p.Expr, v), PromDuration(v.Window), PromDuration(res))
}

// PromDuration formats d as a PromQL duration (whole seconds at least).
func PromDuration(d time.Duration) string {
	s := int64(math.Ceil(d.Seconds()))
	if s <= 0 {
		s = 1
	}
	switch {
	case s%86400 == 0:
		return fmt.Sprintf("%dd", s/86400)
	case s%3600 == 0:
		return fmt.Sprintf("%dh", s/3600)
	case s%60 == 0:
		return fmt.Sprintf("%dm", s/60)
	}
	return fmt.Sprintf("%ds", s)
}

// Steps: "nice" query resolutions.
var steps = []time.Duration{
	15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute,
	15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

// StepFor returns a step giving at most ~points samples over the range.
func StepFor(r time.Duration, points int) time.Duration {
	for _, s := range steps {
		if r/s <= time.Duration(points) {
			return s
		}
	}
	return steps[len(steps)-1]
}

// RateFor returns a rate() window for a step: at least 4 scrapes (of 30s),
// and at least the step so no sample falls between two windows. Long ranges
// read 5m / 1h downsampled data, which needs wider windows.
func RateFor(step time.Duration) time.Duration {
	w := step + 30*time.Second
	if w < 2*time.Minute {
		w = 2 * time.Minute
	}
	return w
}

// Ranges the API accepts.
var Ranges = map[string]time.Duration{
	"15m": 15 * time.Minute, "1h": time.Hour, "3h": 3 * time.Hour, "6h": 6 * time.Hour, "12h": 12 * time.Hour,
	"24h": 24 * time.Hour, "2d": 48 * time.Hour, "7d": 7 * 24 * time.Hour, "14d": 14 * 24 * time.Hour, "30d": 30 * 24 * time.Hour,
}
