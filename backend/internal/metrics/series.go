package metrics

import (
	"math"
	"sort"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

// Line is a chart series.
type Line struct {
	Name     string       `json:"name"`               // pod name, workload "Kind/name", or the label set
	Workload string       `json:"workload,omitempty"` // Workload.ID()
	Mean     float64      `json:"mean"`
	Max      float64      `json:"max"`
	Last     float64      `json:"last"`
	Points   [][2]float64 `json:"points"`
}

// MaxLines caps the series of one chart; the UI folds the rest into "Other".
const MaxLines = 200

// GroupBy shapes pod series: "pod" keeps one line per pod, "workload" combines
// the pods of each workload with the panel's aggregation. Series without a
// pod label (custom panels) are kept as they are.
func GroupBy(series []thanos.Series, ws []Workload, by, agg string) []Line {
	type acc struct {
		workload string
		vals     map[float64][]float64
	}
	groups := map[string]*acc{}
	var order []string
	add := func(key, workload string, points [][2]float64) {
		g, ok := groups[key]
		if !ok {
			g = &acc{workload: workload, vals: map[float64][]float64{}}
			groups[key] = g
			order = append(order, key)
		}
		for _, p := range points {
			g.vals[p[0]] = append(g.vals[p[0]], p[1])
		}
	}
	for _, s := range series {
		ns, pod := s.Metric["namespace"], s.Metric["pod"]
		if pod == "" {
			add(labelString(s.Metric), "", s.Points)
			continue
		}
		w, ok := Assign(ws, ns, pod)
		wid := ""
		if ok {
			wid = w.ID()
		}
		switch {
		case by == "workload" && ok:
			add(w.Kind+"/"+w.Name, wid, s.Points)
		default:
			add(pod, wid, s.Points)
		}
	}
	out := make([]Line, 0, len(order))
	for _, k := range order {
		g := groups[k]
		ts := make([]float64, 0, len(g.vals))
		for t := range g.vals {
			ts = append(ts, t)
		}
		sort.Float64s(ts)
		l := Line{Name: k, Workload: g.workload, Points: make([][2]float64, len(ts))}
		for i, t := range ts {
			l.Points[i] = [2]float64{t, Aggregate(agg, g.vals[t])}
		}
		l.Mean, l.Max, l.Last = stats(l.Points)
		out = append(out, l)
	}
	// Biggest first: the UI colors the first lines and folds the rest.
	sort.SliceStable(out, func(i, j int) bool { return out[i].Mean > out[j].Mean })
	if len(out) > MaxLines {
		out = out[:MaxLines]
	}
	return out
}

// Aggregate combines values with sum, max or avg (default sum).
func Aggregate(agg string, vs []float64) float64 {
	if len(vs) == 0 {
		return 0
	}
	switch agg {
	case "max":
		m := math.Inf(-1)
		for _, v := range vs {
			m = math.Max(m, v)
		}
		return m
	case "avg":
		return sum(vs) / float64(len(vs))
	}
	return sum(vs)
}

func sum(vs []float64) float64 {
	t := 0.0
	for _, v := range vs {
		t += v
	}
	return t
}

func stats(ps [][2]float64) (mean, max, last float64) {
	if len(ps) == 0 {
		return 0, 0, 0
	}
	max = math.Inf(-1)
	for _, p := range ps {
		mean += p[1]
		max = math.Max(max, p[1])
	}
	return mean / float64(len(ps)), max, ps[len(ps)-1][1]
}

func labelString(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "__name__" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return "value"
	}
	s := ""
	for i, k := range keys {
		if i > 0 {
			s += ", "
		}
		s += k + "=" + m[k]
	}
	return s
}
