package metrics

import (
	"strings"
	"testing"
)

func TestOTelBuiltInQueriesAndScope(t *testing.T) {
	labels, err := LabelsFor("otel")
	if err != nil {
		t.Fatal(err)
	}
	expr := `sum by (namespace,pod,container) (container_cpu_usage_seconds_total{namespace="pod",pod=~"a\"namespace",container!="POD",job="container"})`
	want := `sum by (k8s_namespace_name,k8s_pod_name,k8s_container_name) (container_cpu_usage_seconds_total{k8s_namespace_name="pod",k8s_pod_name=~"a\"namespace",k8s_container_name!="POD",job="container"})`
	if got := labels.RewriteBuiltIn(expr); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	w, _ := NewWorkload("Deployment", "shop", "web")
	scope := Scope{ClusterLabel: "k8s_cluster_name", Cluster: "c", Namespaces: []string{"shop"}, Workloads: []Workload{w}, Labels: labels}
	if !strings.Contains(scope.Matchers(), `k8s_cluster_name="c",k8s_namespace_name=~"shop"`) || !strings.HasPrefix(scope.PodMatcher(), `k8s_pod_name=~`) {
		t.Fatalf("scope %s pods %s", scope.Matchers(), scope.PodMatcher())
	}
	if _, err := LabelsFor("unknown"); err == nil {
		t.Fatal("invalid label style accepted")
	}
	panels, err := LoadPanelsFor("", labels, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range panels {
		if p.ID == "cpu" && (!strings.Contains(p.Expr, "by (k8s_namespace_name, k8s_pod_name)") || !strings.Contains(p.Expr, `k8s_container_name!="POD"`)) {
			t.Fatalf("CPU query %s", p.Expr)
		}
		if p.ID == "alerts" && (!strings.Contains(p.ImpactExpr, `grafana_alertstate="alerting"`) || !strings.Contains(p.ImpactExpr, "== 1") || strings.Contains(p.ImpactExpr, "vector(0)")) {
			t.Fatalf("alert impact query %s", p.ImpactExpr)
		}
	}
}
