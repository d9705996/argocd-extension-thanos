package metrics

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

// podCgroupQuerier answers like a runtime that reports usage only for the pod
// cgroup (no container label), e.g. cri-dockerd on cgroup v2.
type podCgroupQuerier struct{ containers []string }

func (q podCgroupQuerier) Query(_ context.Context, expr string, _ time.Time) ([]thanos.Sample, []string, error) {
	pod := map[string]string{"namespace": "shop", "pod": "web-5d4f7c9b8-abcde"}
	with := func(c string) map[string]string {
		m := map[string]string{"container": c}
		for k, v := range pod {
			m[k] = v
		}
		return m
	}
	switch {
	case strings.Contains(expr, "kube_pod_container_resource_requests"):
		var out []thanos.Sample
		for _, c := range q.containers {
			v := 0.5
			if strings.Contains(expr, `"memory"`) {
				v = 256 << 20
			}
			out = append(out, thanos.Sample{Metric: with(c), Value: v})
		}
		return out, nil, nil
	case strings.Contains(expr, "container_cpu_usage_seconds_total"):
		return []thanos.Sample{{Metric: pod, Value: 0.02}}, nil, nil
	case strings.Contains(expr, "container_memory_working_set_bytes"):
		return []thanos.Sample{{Metric: pod, Value: 40 << 20}}, nil, nil
	}
	return nil, nil, nil
}

func (podCgroupQuerier) QueryRange(context.Context, string, time.Time, time.Time, time.Duration) ([]thanos.Series, []string, error) {
	return nil, nil, nil
}

func (podCgroupQuerier) Get(context.Context, string, url.Values, any) ([]string, error) {
	return nil, nil
}

func TestRightsizePodCgroupFallback(t *testing.T) {
	w, _ := NewWorkload("Deployment", "shop", "web")
	scope := Scope{ClusterLabel: "cluster", Cluster: "c", Namespaces: []string{"shop"}, Workloads: []Workload{w}}

	rows, _, err := Rightsize(context.Background(), podCgroupQuerier{[]string{"app"}}, scope, 24*time.Hour, time.Now())
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}

	if r := rows[0]; r.Container != "app" || r.CPUP95 != 0.02 || r.MemMax != 40<<20 || r.CPUVerdict != "over" {
		t.Fatalf("single container should get the pod cgroup usage: %+v", r)
	}

	// Two containers: pod usage can't be split, so no usage is attributed.
	rows, _, _ = Rightsize(context.Background(), podCgroupQuerier{[]string{"app", "sidecar"}}, scope, 24*time.Hour, time.Now())
	for _, r := range rows {
		if r.CPUP95 != 0 || r.CPUVerdict != "no-data" {
			t.Fatalf("multi-container pod got usage: %+v", r)
		}
	}
}

type partialFailureQuerier struct{ podCgroupQuerier }

func (q partialFailureQuerier) Query(ctx context.Context, expr string, at time.Time) ([]thanos.Sample, []string, error) {
	if strings.Contains(expr, "quantile_over_time") && strings.Contains(expr, "container_cpu_usage_seconds_total") {
		return nil, nil, errors.New("query unavailable")
	}
	return q.podCgroupQuerier.Query(ctx, expr, at)
}

func TestRightsizeReportsPartialQueryFailure(t *testing.T) {
	w, _ := NewWorkload("Deployment", "shop", "web")
	scope := Scope{ClusterLabel: "cluster", Cluster: "c", Namespaces: []string{"shop"}, Workloads: []Workload{w}}
	rows, warnings, err := Rightsize(context.Background(), partialFailureQuerier{podCgroupQuerier{[]string{"app"}}}, scope, 24*time.Hour, time.Now())
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "CPU p95 query failed: query unavailable") {
		t.Fatalf("partial failure not reported: %v", warnings)
	}
}
