package metrics

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/argocd"
)

// ImpactMetric compares one panel's value before and after a sync.
type ImpactMetric struct {
	Panel  string   `json:"panel"`
	Title  string   `json:"title"`
	Unit   string   `json:"unit"`
	Better string   `json:"better,omitempty"`
	Before *float64 `json:"before,omitempty"`
	After  *float64 `json:"after,omitempty"`
	// better, worse, same, changed (no preferred direction) or unknown
	Verdict string `json:"verdict"`
	Error   string `json:"error,omitempty"`
}

type SyncImpact struct {
	ID          int64          `json:"id"`
	Revision    string         `json:"revision"`
	Started     time.Time      `json:"started"`
	Deployed    time.Time      `json:"deployed"`
	InitiatedBy string         `json:"initiatedBy,omitempty"`
	Automated   bool           `json:"automated,omitempty"`
	Status      string         `json:"status"` // complete, collecting (after window still open), waiting
	BeforeFrom  time.Time      `json:"beforeFrom"`
	AfterFrom   time.Time      `json:"afterFrom"`
	AfterTo     time.Time      `json:"afterTo"`
	Metrics     []ImpactMetric `json:"metrics"`
}

// Settle skips the rollout itself: the after window starts this long after
// the sync finished.
const Settle = 2 * time.Minute

// Impact compares the window before a sync started with the window after it
// finished, for every panel marked impact.
func Impact(ctx context.Context, q Querier, panels []Panel, v Vars, h argocd.History, window time.Duration, now time.Time) SyncImpact {
	si := SyncImpact{
		ID: h.ID, Revision: h.Rev(), Started: h.Started(), Deployed: h.DeployedAt,
		InitiatedBy: h.InitiatedBy.Username, Automated: h.InitiatedBy.Automated,
		BeforeFrom: h.Started().Add(-window), AfterFrom: h.DeployedAt.Add(Settle),
		Status: "complete", Metrics: []ImpactMetric{},
	}
	si.AfterTo = si.AfterFrom.Add(window)
	after := v
	after.Window = window
	switch {
	case !now.After(si.AfterFrom.Add(time.Minute)):
		si.Status = "waiting"
	case si.AfterTo.After(now):
		si.Status = "collecting"
		si.AfterTo = now
		after.Window = now.Sub(si.AfterFrom).Truncate(time.Second)
	}
	before := v
	before.Window = window

	var mu sync.Mutex
	var wg sync.WaitGroup
	var selected []Panel
	for _, p := range panels {
		if !p.Impact {
			continue
		}
		selected = append(selected, p)
		si.Metrics = append(si.Metrics, ImpactMetric{Panel: p.ID, Title: p.Title, Unit: p.Unit, Better: p.Better})
	}
	for idx, p := range selected {
		run := func(vars Vars, at time.Time, set func(*ImpactMetric, *float64)) {
			defer wg.Done()
			samples, _, err := q.Query(ctx, p.ImpactQuery(vars), at)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				si.Metrics[idx].Error = err.Error()
				return
			}
			if len(samples) > 0 {
				val := samples[0].Value
				set(&si.Metrics[idx], &val)
			}
		}
		wg.Add(1)
		go run(before, si.Started, func(m *ImpactMetric, f *float64) { m.Before = f })
		if si.Status != "waiting" {
			wg.Add(1)
			go run(after, si.AfterTo, func(m *ImpactMetric, f *float64) { m.After = f })
		}
	}
	wg.Wait()
	for i := range si.Metrics {
		si.Metrics[i].Verdict = verdict(si.Metrics[i])
	}
	return si
}

// Differences below these are noise.
var noise = map[string]float64{
	"cores": 0.005, "bytes": 4 << 20, "percent": 0.02, "count": 0.5, "Bps": 1024, "reqps": 0.1, "seconds": 0.005,
}

func verdict(m ImpactMetric) string {
	if m.Before == nil || m.After == nil {
		return "unknown"
	}
	b, a := *m.Before, *m.After
	if math.Abs(a-b) <= math.Max(0.1*math.Abs(b), noise[m.Unit]) {
		return "same"
	}
	switch {
	case m.Better == "lower" && a < b, m.Better == "higher" && a > b:
		return "better"
	case m.Better == "lower", m.Better == "higher":
		return "worse"
	}
	return "changed"
}
