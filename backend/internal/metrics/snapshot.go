package metrics

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

// Querier is the part of thanos.Client the backend uses (tests fake it).
type Querier interface {
	Query(ctx context.Context, expr string, t time.Time) ([]thanos.Sample, []string, error)
	QueryRange(ctx context.Context, expr string, start, end time.Time, step time.Duration) ([]thanos.Series, []string, error)
	Get(ctx context.Context, path string, params url.Values, out any) ([]string, error)
}

type PodKey struct{ Namespace, Pod string }

// PodStats are the current values of one pod.
type PodStats struct {
	CPU, Memory                                float64
	CPURequest, CPULimit, MemRequest, MemLimit float64
	Restarts                                   float64 // last hour
	Ready                                      bool
	OOMKilled                                  bool // last termination of a container was an OOM kill
}

type Alert struct {
	Name        string            `json:"name"`
	Severity    string            `json:"severity,omitempty"`
	State       string            `json:"state"` // firing, pending
	Labels      map[string]string `json:"labels"`
	ActiveAt    *time.Time        `json:"activeAt,omitempty"`
	Summary     string            `json:"summary,omitempty"`
	Description string            `json:"description,omitempty"`
	RunbookURL  string            `json:"runbookUrl,omitempty"`
}

// Snapshot is the current state of every pod and alert of one cluster. One
// snapshot serves every application on the cluster, so the global page costs
// a fixed number of queries per cluster, not per application.
type Snapshot struct {
	At         time.Time
	Pods       map[PodKey]*PodStats
	Alerts     []Alert
	Warnings   []string
	Errors     []string // queries that failed (the rest of the snapshot is usable)
	AlertError error
}

type snapQuery struct {
	name  string
	expr  string // "{%s}" is replaced by the cluster matcher plus extra
	extra string
	alt   string // if set: fallback matchers for pods without series under extra
	set   func(*PodStats, float64)
}

// lookback names the queries over a past window (increase over 1h): they also
// return pods deleted since, so they only add to pods that exist now.
var lookback = map[string]bool{"restarts": true}

var snapQueries = []snapQuery{
	{"cpu", `sum by (namespace, pod) (rate(container_cpu_usage_seconds_total{%s}[5m]))`, container, `container="",pod!=""`, func(p *PodStats, v float64) { p.CPU = v }},
	{"memory", `sum by (namespace, pod) (container_memory_working_set_bytes{%s})`, container, `container="",pod!=""`, func(p *PodStats, v float64) { p.Memory = v }},
	{"cpu requests", `sum by (namespace, pod) (kube_pod_container_resource_requests{%s})`, `resource="cpu"`, "", func(p *PodStats, v float64) { p.CPURequest = v }},
	{"cpu limits", `sum by (namespace, pod) (kube_pod_container_resource_limits{%s})`, `resource="cpu"`, "", func(p *PodStats, v float64) { p.CPULimit = v }},
	{"memory requests", `sum by (namespace, pod) (kube_pod_container_resource_requests{%s})`, `resource="memory"`, "", func(p *PodStats, v float64) { p.MemRequest = v }},
	{"memory limits", `sum by (namespace, pod) (kube_pod_container_resource_limits{%s})`, `resource="memory"`, "", func(p *PodStats, v float64) { p.MemLimit = v }},
	{"restarts", `sum by (namespace, pod) (increase(kube_pod_container_status_restarts_total{%s}[1h]))`, "", "", func(p *PodStats, v float64) { p.Restarts = v }},
	{"ready", `sum by (namespace, pod) (kube_pod_status_ready{%s})`, `condition="true"`, "", func(p *PodStats, v float64) { p.Ready = v > 0 }},
	{"oom", `max by (namespace, pod) (kube_pod_container_status_last_terminated_reason{%s})`, `reason="OOMKilled"`, "", func(p *PodStats, v float64) { p.OOMKilled = v > 0 }},
}

// Snapshots caches one snapshot per cluster.
type Snapshots struct {
	Q             Querier
	ClusterLabel  string
	Labels        Labels
	GrafanaAlerts bool
	TTL           time.Duration
	Now           func() time.Time

	mu      sync.Mutex
	entries map[string]*snapEntry
}

type snapEntry struct {
	mu   sync.Mutex // one load at a time per cluster
	snap *Snapshot
}

// Get returns the cluster's snapshot, loading it when older than the TTL.
func (s *Snapshots) Get(ctx context.Context, cluster string) (*Snapshot, error) {
	s.mu.Lock()
	if s.entries == nil {
		s.entries = map[string]*snapEntry{}
	}
	e, ok := s.entries[cluster]
	if !ok {
		e = &snapEntry{}
		s.entries[cluster] = e
	}
	s.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.snap != nil && s.now().Sub(e.snap.At) < s.ttl() {
		return e.snap, nil
	}
	snap, err := s.load(ctx, cluster)
	if err != nil {
		return nil, err
	}
	e.snap = snap
	return snap, nil
}

func (s *Snapshots) load(ctx context.Context, cluster string) (*Snapshot, error) {
	sel := ClusterMatcher(s.ClusterLabel, cluster)
	snap := &Snapshot{At: s.now(), Pods: map[PodKey]*PodStats{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var firstErr error
	failed := 0
	note := func(name string, warnings []string, err error) {
		snap.Warnings = appendUnique(snap.Warnings, warnings...)
		if err != nil {
			failed++
			snap.Errors = append(snap.Errors, name+": "+err.Error())
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	type deferred struct {
		q       snapQuery
		samples []thanos.Sample
	}
	var later []deferred
	for _, q := range snapQueries {
		wg.Add(1)
		go func(q snapQuery) {
			defer wg.Done()
			expr := strings.Replace(q.expr, "%s", Join(sel, q.extra), 1)
			if q.alt != "" {
				expr = "(" + expr + ") or (" + strings.Replace(q.expr, "%s", Join(sel, q.alt), 1) + ")"
			}
			expr = s.Labels.RewriteBuiltIn(expr)
			samples, warnings, err := s.Q.Query(ctx, expr, time.Time{})
			mu.Lock()
			defer mu.Unlock()
			note(q.name, warnings, err)
			if lookback[q.name] {
				later = append(later, deferred{q, samples})
				return
			}
			for _, smp := range samples {
				k := PodKey{smp.Metric["namespace"], smp.Metric["pod"]}
				if k.Pod == "" {
					continue
				}
				p := snap.Pods[k]
				if p == nil {
					p = &PodStats{}
					snap.Pods[k] = p
				}
				q.set(p, smp.Value)
			}
		}(q)
	}
	var alerts, forState []thanos.Sample
	var rules []ruleAlert
	wg.Add(1)
	go func() {
		defer wg.Done()
		expr := "ALERTS{" + sel + "}"
		if s.GrafanaAlerts {
			expr = `GRAFANA_ALERTS{` + Join(sel, `grafana_alertstate=~"alerting|pending"`) + `} == 1`
		}
		a, warnings, err := s.Q.Query(ctx, expr, time.Time{})
		mu.Lock()
		defer mu.Unlock()
		note("alerts", warnings, err)
		snap.AlertError = err
		alerts = a
	}()
	if !s.GrafanaAlerts {
		wg.Add(2)
		go func() {
			defer wg.Done()
			a, _, err := s.Q.Query(ctx, "ALERTS_FOR_STATE{"+sel+"}", time.Time{})
			if err == nil {
				mu.Lock()
				forState = a
				mu.Unlock()
			}
		}()
		go func() {
			defer wg.Done()
			// Optional metadata from the rules API.
			var d struct {
				Alerts []ruleAlert `json:"alerts"`
			}
			if _, err := s.Q.Get(ctx, "/api/v1/alerts", nil, &d); err == nil {
				mu.Lock()
				rules = d.Alerts
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if s.GrafanaAlerts {
		snap.Warnings = append(snap.Warnings, "Grafana alert state may be incomplete if state-history remote write is unavailable; start times, annotations, clusterless and namespaceless alerts are not included")
		for _, alert := range alerts {
			switch alert.Metric["grafana_alertstate"] {
			case "alerting":
				alert.Metric["alertstate"] = "firing"
			case "pending":
				alert.Metric["alertstate"] = "pending"
			}
		}
	}
	for _, d := range later {
		for _, smp := range d.samples {
			if p := snap.Pods[PodKey{smp.Metric["namespace"], smp.Metric["pod"]}]; p != nil {
				d.q.set(p, smp.Value)
			}
		}
	}
	if failed == len(snapQueries)+1 {
		return nil, firstErr
	}
	snap.Alerts = buildAlerts(alerts, forState, rules)
	return snap, nil
}

type ruleAlert struct {
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	ActiveAt    *time.Time        `json:"activeAt"`
}

func buildAlerts(alerts, forState []thanos.Sample, rules []ruleAlert) []Alert {
	activeAt := map[string]time.Time{}
	for _, f := range forState {
		activeAt[alertKey(f.Metric)] = time.Unix(int64(f.Value), 0).UTC()
	}
	out := make([]Alert, 0, len(alerts))
	for _, a := range alerts {
		labels := map[string]string{}
		for k, v := range a.Metric {
			if k != "__name__" && k != "alertstate" {
				labels[k] = v
			}
		}
		al := Alert{Name: labels["alertname"], Severity: labels["severity"], State: a.Metric["alertstate"], Labels: labels}
		if t, ok := activeAt[alertKey(a.Metric)]; ok {
			al.ActiveAt = &t
		}
		if r := matchRule(labels, rules); r != nil {
			al.Summary = firstOf(r.Annotations, "summary", "message")
			al.Description = r.Annotations["description"]
			al.RunbookURL = safeURL(firstOf(r.Annotations, "runbook_url", "runbook"))
			if al.ActiveAt == nil && r.ActiveAt != nil {
				al.ActiveAt = r.ActiveAt
			}
		}
		out = append(out, al)
	}
	sort.Slice(out, func(i, j int) bool {
		if severityRank(out[i].Severity) != severityRank(out[j].Severity) {
			return severityRank(out[i].Severity) < severityRank(out[j].Severity)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func alertKey(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "__name__" && k != "alertstate" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "\x00" + m[k] + "\x00")
	}
	return b.String()
}

// matchRule finds the rules API alert for an ALERTS series: same name, and
// every label both have is equal (the two may differ in external labels).
func matchRule(labels map[string]string, rules []ruleAlert) *ruleAlert {
	var best *ruleAlert
	bestN := -1
	for i := range rules {
		r := &rules[i]
		if r.Labels["alertname"] != labels["alertname"] {
			continue
		}
		n, ok := 0, true
		for k, v := range r.Labels {
			if lv, has := labels[k]; has {
				if lv != v {
					ok = false
					break
				}
				n++
			}
		}
		if ok && n > bestN {
			best, bestN = r, n
		}
	}
	return best
}

func firstOf(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if m[k] != "" {
			return m[k]
		}
	}
	return ""
}

// Only http(s) links are passed to the browser.
func safeURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return s
}

func severityRank(s string) int {
	switch strings.ToLower(s) {
	case "critical":
		return 0
	case "error", "high":
		return 1
	case "warning", "medium":
		return 2
	case "info", "low":
		return 3
	}
	return 4
}

func appendUnique(list []string, add ...string) []string {
	for _, a := range add {
		dup := false
		for _, l := range list {
			if l == a {
				dup = true
				break
			}
		}
		if !dup {
			list = append(list, a)
		}
	}
	return list
}

func (s *Snapshots) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Snapshots) ttl() time.Duration {
	if s.TTL > 0 {
		return s.TTL
	}
	return 20 * time.Second
}
