package metrics

import (
	"testing"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/argocd"
)

func TestPodPatterns(t *testing.T) {
	cases := []struct {
		kind, name, pod string
		want            bool
	}{
		{"Deployment", "web", "web-7d9f8c6b5-abcde", true},
		{"Deployment", "web", "web-api-7d9f8c6b5-abcde", false},
		{"Deployment", "web", "web-backend-7d9f8c6b5-abcde", false},
		{"Deployment", "web.v2", "webxv2-7d9f8c6b5-abcde", false}, // dots are literal
		{"StatefulSet", "db", "db-0", true},
		{"StatefulSet", "db", "db-12", true},
		{"StatefulSet", "db", "db-a", false},
		{"DaemonSet", "agent", "agent-x7k2p", true},
		{"CronJob", "backup", "backup-28912345-x7k2p", true},
		{"Job", "migrate", "migrate-x7k2p", true},
		{"Pod", "single", "single", true},
		{"Pod", "single", "single-1", false},
	}
	for _, c := range cases {
		w, ok := NewWorkload(c.kind, "ns", c.name)
		if !ok {
			t.Fatalf("no workload for %s", c.kind)
		}
		if got := w.Match("ns", c.pod); got != c.want {
			t.Errorf("%s %s ~ %s = %v, want %v", c.kind, c.name, c.pod, got, c.want)
		}
		if w.Match("other", c.pod) {
			t.Errorf("namespace must match")
		}
	}
	if _, ok := NewWorkload("Service", "ns", "web"); ok {
		t.Error("Service has no pods")
	}
}

func TestAssignLongestName(t *testing.T) {
	a, _ := NewWorkload("Deployment", "ns", "web")
	b, _ := NewWorkload("Job", "ns", "web-migrate")
	w, ok := Assign([]Workload{a, b}, "ns", "web-migrate-x7k2p")
	if !ok || w.Name != "web-migrate" {
		t.Errorf("assigned to %+v", w)
	}
}

func TestWorkloadsAndScope(t *testing.T) {
	app := &argocd.Application{}
	app.Spec.Destination.Namespace = "shop"
	app.Status.Resources = []argocd.Resource{
		{Group: "apps", Kind: "Deployment", Namespace: "shop", Name: "web"},
		{Group: "", Kind: "Service", Namespace: "shop", Name: "web"},
		{Group: "argoproj.io", Kind: "Rollout", Namespace: "shop", Name: "api"},
		{Group: "example.com", Kind: "Deployment", Namespace: "shop", Name: "fake"},
		{Group: "apps", Kind: "StatefulSet", Namespace: "data", Name: "db"},
	}
	ws := Workloads(app)
	if len(ws) != 3 {
		t.Fatalf("workloads = %+v", ws)
	}
	s := Scope{ClusterLabel: "cluster", Cluster: "prod", Namespaces: app.Namespaces(), Workloads: ws}
	if got := s.Matchers(); got != `cluster="prod",namespace=~"data|shop"` {
		t.Errorf("matchers = %s", got)
	}
	if got := s.PodMatcher(); got != `pod=~"api-[a-z0-9]{5,10}-[a-z0-9]{5}|db-[0-9]+|web-[a-z0-9]{5,10}-[a-z0-9]{5}"` {
		t.Errorf("pods = %s", got)
	}
	if got := (Scope{Namespaces: []string{"a"}}).Matchers(); got != `namespace=~"a"` {
		t.Errorf("single cluster matchers = %s", got)
	}
	if got := (Scope{}).PodMatcher(); got != `pod="__none__"` {
		t.Errorf("empty pods = %s", got)
	}
}
