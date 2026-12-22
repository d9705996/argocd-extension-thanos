package metrics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExpand(t *testing.T) {
	w, _ := NewWorkload("Deployment", "shop", "web")
	v := Vars{Scope: Scope{ClusterLabel: "cluster", Cluster: "prod", Namespaces: []string{"shop"}, Workloads: []Workload{w}}, Rate: 150 * time.Second, Window: 30 * time.Minute, App: "web"}
	got := Expand(`rate(x{$scope,$pods}[$rate]) and y{app="$app"}[$window]`, v)
	want := `rate(x{cluster="prod",namespace=~"shop",pod=~"web-[a-z0-9]{5,10}-[a-z0-9]{5}"}[150s]) and y{app="web"}[30m]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for _, p := range DefaultPanels() {
		q := p.ImpactQuery(v)
		if strings.Contains(q, "$") {
			t.Errorf("panel %s: unexpanded placeholder in %s", p.ID, q)
		}
	}
	cpu := DefaultPanels()[0].ImpactQuery(v)
	if !strings.HasPrefix(cpu, "avg_over_time((sum((sum by (namespace, pod)") || !strings.HasSuffix(cpu, ")[30m:1m])") {
		t.Errorf("cpu impact = %s", cpu)
	}
}

func TestStepsAndDurations(t *testing.T) {
	if s := StepFor(time.Hour, 240); s != 15*time.Second {
		t.Errorf("1h step = %v", s)
	}
	if s := StepFor(7*24*time.Hour, 240); s != time.Hour {
		t.Errorf("7d step = %v", s)
	}
	if d := PromDuration(90 * time.Second); d != "90s" {
		t.Errorf("duration = %s", d)
	}
	if d := PromDuration(48 * time.Hour); d != "2d" {
		t.Errorf("duration = %s", d)
	}
	if r := RateFor(15 * time.Second); r != 2*time.Minute {
		t.Errorf("rate = %v", r)
	}
}

func TestLoadPanels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "panels.json")
	if err := os.WriteFile(path, []byte(`{"panels":[
		{"id":"rps","title":"Requests","unit":"reqps","agg":"sum","expr":"sum by (namespace, pod) (rate(http_requests_total{$scope,$pods}[$rate]))"},
		{"id":"cpu","title":"CPU","unit":"cores","expr":"sum by (namespace, pod) (x{$scope})"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ps, err := LoadPanels(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != len(DefaultPanels())+1 || ps[0].Title != "CPU" || ps[len(ps)-1].ID != "rps" {
		t.Errorf("panels = %+v", ps)
	}
	if ps, _ := LoadPanels(filepath.Join(dir, "missing.json")); len(ps) != len(DefaultPanels()) {
		t.Error("missing file must give the defaults")
	}

	if err := os.WriteFile(path, []byte(`{"panels":[{"id":"leak","title":"x","unit":"count","expr":"sum(up)"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPanels(path); err == nil || !strings.Contains(err.Error(), "$scope") {
		t.Errorf("a panel without $scope must be rejected, got %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"panels":[{"id":"Bad id","expr":"x{$scope}"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPanels(path); err == nil {
		t.Error("bad id must be rejected")
	}
}
