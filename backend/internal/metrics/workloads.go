// Package metrics builds the PromQL the backend runs for an application and
// shapes the results: pods are matched to the workloads Argo CD manages, and
// every query is limited to the application's cluster and namespaces.
package metrics

import (
	"regexp"
	"sort"
	"strings"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/argocd"
	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

// Workload is a managed resource that owns pods.
type Workload struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	pattern   string // RE2, matches the names of its pods
	re        *regexp.Regexp
}

// ID is "<Kind>/<namespace>/<name>".
func (w Workload) ID() string { return w.Kind + "/" + w.Namespace + "/" + w.Name }

// Pod name suffixes Kubernetes controllers generate. Prometheus and Go both
// use RE2, and Prometheus anchors regex matchers, as Match does here.
var podSuffix = map[string]string{
	"Deployment":  `-[a-z0-9]{5,10}-[a-z0-9]{5}`, // <rs hash>-<random>
	"Rollout":     `-[a-z0-9]{5,10}-[a-z0-9]{5}`, // Argo Rollouts, same as Deployment
	"ReplicaSet":  `-[a-z0-9]{5}`,
	"StatefulSet": `-[0-9]+`,
	"DaemonSet":   `-[a-z0-9]{5}`,
	"Job":         `-[a-z0-9]{5}`,
	"CronJob":     `-[0-9]+-[a-z0-9]{5}`, // <schedule time>-<random>
	"Pod":         ``,
}

// WorkloadKinds are the kinds the extension shows metrics for.
func WorkloadKinds() []string {
	out := make([]string, 0, len(podSuffix))
	for k := range podSuffix {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// NewWorkload returns the workload for a kind, or false for kinds without pods.
func NewWorkload(kind, namespace, name string) (Workload, bool) {
	suffix, ok := podSuffix[kind]
	if !ok || name == "" || namespace == "" {
		return Workload{}, false
	}
	p := regexp.QuoteMeta(name) + suffix
	return Workload{Kind: kind, Namespace: namespace, Name: name, pattern: p, re: regexp.MustCompile("^(?:" + p + ")$")}, true
}

// Workloads returns the pod-owning resources Argo CD manages for the app.
// ReplicaSets and Pods owned by a managed Deployment are not listed by Argo
// CD as managed, so they are covered by the Deployment's pattern.
func Workloads(app *argocd.Application) []Workload {
	var out []Workload
	for _, r := range app.Status.Resources {
		if r.Group != "" && r.Group != "apps" && r.Group != "batch" && (r.Group != "argoproj.io" || r.Kind != "Rollout") {
			continue
		}
		if w, ok := NewWorkload(r.Kind, r.Namespace, r.Name); ok {
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

// Match tells whether a pod belongs to the workload.
func (w Workload) Match(namespace, pod string) bool {
	return w.Namespace == namespace && w.re.MatchString(pod)
}

// Assign returns the workload a pod belongs to. When several match (a
// Deployment "web" and a Job "web-migrate-abcde"...), the longest name wins.
func Assign(ws []Workload, namespace, pod string) (Workload, bool) {
	var best Workload
	found := false
	for _, w := range ws {
		if w.Match(namespace, pod) && (!found || len(w.Name) > len(best.Name)) {
			best, found = w, true
		}
	}
	return best, found
}

// Scope limits queries to one cluster and a set of namespaces and pods.
type Scope struct {
	ClusterLabel string // external label naming the cluster; empty: single cluster
	Cluster      string // its value
	Namespaces   []string
	Workloads    []Workload
	Labels       Labels
}

// Matchers is the "$scope" placeholder: cluster and namespace matchers.
func (s Scope) Matchers() string {
	var m []string
	if s.ClusterLabel != "" {
		m = append(m, s.ClusterLabel+"="+thanos.Quote(s.Cluster))
	}
	ns := make([]string, len(s.Namespaces))
	for i, n := range s.Namespaces {
		ns[i] = regexp.QuoteMeta(n)
	}
	m = append(m, s.Labels.defaults().Namespace+"=~"+thanos.Quote(strings.Join(ns, "|")))
	return strings.Join(m, ",")
}

// PodMatcher is the "$pods" placeholder: the pods of the scope's workloads.
// With no workloads it matches nothing.
func (s Scope) PodMatcher() string {
	if len(s.Workloads) == 0 {
		return s.Labels.defaults().Pod + `="__none__"`
	}
	set := map[string]bool{}
	var ps []string
	for _, w := range s.Workloads {
		if !set[w.pattern] {
			set[w.pattern] = true
			ps = append(ps, w.pattern)
		}
	}
	sort.Strings(ps)
	return s.Labels.defaults().Pod + "=~" + thanos.Quote(strings.Join(ps, "|"))
}

// ClusterMatcher selects the whole cluster (for the shared snapshot).
func ClusterMatcher(label, value string) string {
	if label == "" {
		return ""
	}
	return label + "=" + thanos.Quote(value)
}

// Join joins non-empty matchers.
func Join(ms ...string) string {
	var out []string
	for _, m := range ms {
		if m != "" {
			out = append(out, m)
		}
	}
	return strings.Join(out, ",")
}
