package metrics

import (
	"testing"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

func TestGroupBy(t *testing.T) {
	web, _ := NewWorkload("Deployment", "shop", "web")
	db, _ := NewWorkload("StatefulSet", "shop", "db")
	series := []thanos.Series{
		{Metric: map[string]string{"namespace": "shop", "pod": "web-5d4f7c9b8-aaaaa"}, Points: [][2]float64{{1, 1}, {2, 2}}},
		{Metric: map[string]string{"namespace": "shop", "pod": "web-5d4f7c9b8-bbbbb"}, Points: [][2]float64{{1, 3}, {2, 4}}},
		{Metric: map[string]string{"namespace": "shop", "pod": "db-0"}, Points: [][2]float64{{1, 10}}},
		{Metric: map[string]string{"route": "/api"}, Points: [][2]float64{{1, 5}}},
	}
	lines := GroupBy(series, []Workload{web, db}, "workload", "sum")
	if len(lines) != 3 {
		t.Fatalf("lines = %+v", lines)
	}
	if lines[0].Name != "StatefulSet/db" || lines[0].Workload != "StatefulSet/shop/db" {
		t.Errorf("biggest first: %+v", lines[0])
	}
	var w Line
	for _, l := range lines {
		if l.Name == "Deployment/web" {
			w = l
		}
	}
	if len(w.Points) != 2 || w.Points[0][1] != 4 || w.Points[1][1] != 6 || w.Max != 6 || w.Last != 6 || w.Mean != 5 {
		t.Errorf("web = %+v", w)
	}
	if lines[2].Name != "route=/api" && lines[1].Name != "route=/api" {
		t.Errorf("series without pod kept by labels: %+v", lines)
	}

	byPod := GroupBy(series, []Workload{web, db}, "pod", "max")
	if len(byPod) != 4 {
		t.Errorf("by pod = %+v", byPod)
	}
	if Aggregate("max", []float64{1, 3, 2}) != 3 || Aggregate("avg", []float64{1, 3}) != 2 || Aggregate("", []float64{1, 3}) != 4 {
		t.Error("aggregate")
	}
}
