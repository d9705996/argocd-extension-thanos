package metrics

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
)

// Sizing compares one container's usage over a long range (where Thanos'
// retention pays off) with its requests and limits.
type Sizing struct {
	Workload  string `json:"workload"` // Workload.ID()
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Container string `json:"container"`
	Pods      int    `json:"pods"` // current pods

	CPUP95 float64 `json:"cpuP95"`
	CPUMax float64 `json:"cpuMax"`
	MemP95 float64 `json:"memP95"`
	MemMax float64 `json:"memMax"`

	CPURequest float64 `json:"cpuRequest"` // 0: not set
	CPULimit   float64 `json:"cpuLimit"`
	MemRequest float64 `json:"memRequest"`
	MemLimit   float64 `json:"memLimit"`

	RecCPURequest float64 `json:"recCpuRequest"`
	RecMemRequest float64 `json:"recMemRequest"`
	RecMemLimit   float64 `json:"recMemLimit"`

	// ok, over (request far above use), under (use above request),
	// missing (no request), oom-risk (memory peak near the limit), no-data
	CPUVerdict string  `json:"cpuVerdict"`
	MemVerdict string  `json:"memVerdict"`
	CPUSavings float64 `json:"cpuSavings"` // cores that could be released (all pods)
	MemSavings float64 `json:"memSavings"` // bytes
}

const (
	headroomCPU    = 1.15
	headroomMem    = 1.15
	headroomMemLim = 1.3
	minCPU         = 0.01
	minMem         = 16 << 20
)

// Rightsize reads usage percentiles over the range and current requests and
// limits, per container of each workload.
func Rightsize(ctx context.Context, q Querier, scope Scope, r time.Duration, now time.Time) ([]Sizing, []string, error) {
	res := r / 2000
	if res < 5*time.Minute {
		res = 5 * time.Minute
	}
	res = res.Truncate(time.Minute)
	rateW := 2 * res
	// Container series, or the pod cgroup (no container label) for pods whose
	// runtime reports no container-level series; see perPod.
	base := Join(scope.Matchers(), scope.PodMatcher())
	usage := func(f func(sel string) string) string {
		return fmt.Sprintf(`sum by (namespace, pod, container) (%s) or on (namespace, pod) sum by (namespace, pod) (%s)`,
			f(Join(base, container)), f(Join(base, `container=""`)))
	}
	cpu := usage(func(sel string) string {
		return fmt.Sprintf(`rate(container_cpu_usage_seconds_total{%s}[%s])`, sel, PromDuration(rateW))
	})
	mem := usage(func(sel string) string { return fmt.Sprintf(`container_memory_working_set_bytes{%s}`, sel) })
	subquery := func(expr string) string {
		return fmt.Sprintf("(%s)[%s:%s]", expr, PromDuration(r), PromDuration(res))
	}
	spec := func(metric, resource string) string {
		return fmt.Sprintf(`max by (namespace, pod, container) (%s{%s,resource=%q})`, metric, Join(scope.Matchers(), scope.PodMatcher()), resource)
	}
	queries := []struct {
		name string
		expr string
		set  func(*Sizing, float64)
	}{
		{"CPU p95", "quantile_over_time(0.95, " + subquery(cpu) + ")", func(s *Sizing, v float64) { s.CPUP95 = math.Max(s.CPUP95, v) }},
		{"CPU maximum", "max_over_time(" + subquery(cpu) + ")", func(s *Sizing, v float64) { s.CPUMax = math.Max(s.CPUMax, v) }},
		{"memory p95", "quantile_over_time(0.95, " + subquery(mem) + ")", func(s *Sizing, v float64) { s.MemP95 = math.Max(s.MemP95, v) }},
		{"memory maximum", "max_over_time(" + subquery(mem) + ")", func(s *Sizing, v float64) { s.MemMax = math.Max(s.MemMax, v) }},
		{"CPU requests", spec("kube_pod_container_resource_requests", "cpu"), func(s *Sizing, v float64) { s.CPURequest = math.Max(s.CPURequest, v) }},
		{"CPU limits", spec("kube_pod_container_resource_limits", "cpu"), func(s *Sizing, v float64) { s.CPULimit = math.Max(s.CPULimit, v) }},
		{"memory requests", spec("kube_pod_container_resource_requests", "memory"), func(s *Sizing, v float64) { s.MemRequest = math.Max(s.MemRequest, v) }},
		{"memory limits", spec("kube_pod_container_resource_limits", "memory"), func(s *Sizing, v float64) { s.MemLimit = math.Max(s.MemLimit, v) }},
	}

	rows := map[string]*Sizing{}
	pods := map[string]map[string]bool{}
	measured := map[string]bool{}            // rows with container-level usage
	podLevel := map[string]map[int]float64{} // workload -> query -> pod cgroup usage
	var mu sync.Mutex
	var wg sync.WaitGroup
	var warnings []string
	var firstErr error
	for i, qq := range queries {
		wg.Add(1)
		go func(i int, name, expr string, set func(*Sizing, float64)) {
			defer wg.Done()
			samples, w, err := q.Query(ctx, expr, now)
			mu.Lock()
			defer mu.Unlock()
			warnings = appendUnique(warnings, w...)
			if err != nil {
				warnings = appendUnique(warnings, fmt.Sprintf("%s query failed: %v", name, err))
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			for _, smp := range samples {
				ns, pod, c := smp.Metric["namespace"], smp.Metric["pod"], smp.Metric["container"]
				w, ok := Assign(scope.Workloads, ns, pod)
				if !ok {
					continue
				}
				if c == "" {
					if i < 4 {
						if podLevel[w.ID()] == nil {
							podLevel[w.ID()] = map[int]float64{}
						}
						podLevel[w.ID()][i] = math.Max(podLevel[w.ID()][i], smp.Value)
					}
					continue
				}
				key := w.ID() + "|" + c
				row := rows[key]
				if row == nil {
					row = &Sizing{Workload: w.ID(), Kind: w.Kind, Namespace: w.Namespace, Name: w.Name, Container: c}
					rows[key] = row
					pods[key] = map[string]bool{}
				}
				if i >= 4 { // requests / limits: pods that exist now
					pods[key][pod] = true
				} else {
					measured[key] = true
				}
				set(row, smp.Value)
			}
		}(i, qq.name, scope.Labels.RewriteBuiltIn(qq.expr), qq.set)
	}
	wg.Wait()
	if firstErr != nil && len(rows) == 0 {
		return nil, warnings, firstErr
	}
	// Pod cgroup usage can only be attributed to a container when the
	// workload has a single one.
	perWorkload := map[string][]string{}
	for k, row := range rows {
		perWorkload[row.Workload] = append(perWorkload[row.Workload], k)
	}
	for wid, vals := range podLevel {
		if keys := perWorkload[wid]; len(keys) == 1 && !measured[keys[0]] {
			for i, v := range vals {
				queries[i].set(rows[keys[0]], v)
			}
		}
	}
	out := make([]Sizing, 0, len(rows))
	for k, row := range rows {
		row.Pods = len(pods[k])
		recommend(row)
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Workload != out[j].Workload {
			return out[i].Workload < out[j].Workload
		}
		return out[i].Container < out[j].Container
	})
	return out, warnings, nil
}

func recommend(s *Sizing) {
	if s.CPUMax == 0 && s.MemMax == 0 {
		s.CPUVerdict, s.MemVerdict = "no-data", "no-data"
		return
	}
	s.RecCPURequest = math.Max(roundUp(s.CPUP95*headroomCPU, 0.005), minCPU)
	s.RecMemRequest = math.Max(roundUp(s.MemP95*headroomMem, 4<<20), minMem)
	s.RecMemLimit = math.Max(roundUp(s.MemMax*headroomMemLim, 4<<20), s.RecMemRequest)
	pods := float64(max(s.Pods, 1))

	switch {
	case s.CPURequest == 0:
		s.CPUVerdict = "missing"
	case s.CPURequest < s.CPUP95:
		s.CPUVerdict = "under"
	case s.CPURequest > 2*s.RecCPURequest && s.CPURequest-s.RecCPURequest >= 0.05:
		s.CPUVerdict = "over"
		s.CPUSavings = (s.CPURequest - s.RecCPURequest) * pods
	default:
		s.CPUVerdict = "ok"
	}
	switch {
	case s.MemLimit > 0 && s.MemMax > 0.9*s.MemLimit:
		s.MemVerdict = "oom-risk"
	case s.MemRequest == 0:
		s.MemVerdict = "missing"
	case s.MemRequest < s.MemP95:
		s.MemVerdict = "under"
	case s.MemRequest > 2*s.RecMemRequest && s.MemRequest-s.RecMemRequest >= 64<<20:
		s.MemVerdict = "over"
		s.MemSavings = (s.MemRequest - s.RecMemRequest) * pods
	default:
		s.MemVerdict = "ok"
	}
}

func roundUp(v, unit float64) float64 {
	return math.Ceil(v/unit) * unit
}
