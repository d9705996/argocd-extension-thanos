package metrics

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

// rolloutQuerier: pod "new" replaced pod "old" a few minutes ago. Only the
// restarts query (increase over 1h) still returns the old pod.
type rolloutQuerier struct{}

func (rolloutQuerier) Query(_ context.Context, expr string, _ time.Time) ([]thanos.Sample, []string, error) {
	pod := func(name string, v float64) thanos.Sample {
		return thanos.Sample{Metric: map[string]string{"namespace": "shop", "pod": name}, Value: v}
	}
	switch {
	case strings.Contains(expr, "restarts_total"):
		return []thanos.Sample{pod("web-5d4f7c9b8-old01", 2), pod("web-6f974d7b44-new01", 1)}, nil, nil
	case strings.Contains(expr, "kube_pod_status_ready"):
		return []thanos.Sample{pod("web-6f974d7b44-new01", 1)}, nil, nil
	case strings.HasPrefix(expr, "ALERTS"):
		return nil, nil, nil
	}
	return nil, nil, nil
}

func (rolloutQuerier) QueryRange(context.Context, string, time.Time, time.Time, time.Duration) ([]thanos.Series, []string, error) {
	return nil, nil, nil
}

func (rolloutQuerier) Get(context.Context, string, url.Values, any) ([]string, error) {
	return nil, thanos.ErrNotFound
}

func TestSnapshotIgnoresDeletedPodsInLookback(t *testing.T) {
	s := &Snapshots{Q: rolloutQuerier{}, ClusterLabel: "cluster", TTL: time.Minute}
	snap, err := s.Get(context.Background(), "c")
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Pods) != 1 {
		t.Fatalf("pods = %v, want only the current one", snap.Pods)
	}
	if p := snap.Pods[PodKey{"shop", "web-6f974d7b44-new01"}]; p == nil || p.Restarts != 1 || !p.Ready {
		t.Fatalf("current pod = %+v", p)
	}
}
