package metrics

import (
	"sort"
)

// Stats are current totals for a workload or an application.
type Stats struct {
	Pods       int     `json:"pods"`
	Ready      int     `json:"ready"`
	CPU        float64 `json:"cpu"` // cores
	CPURequest float64 `json:"cpuRequest"`
	CPULimit   float64 `json:"cpuLimit"`
	Memory     float64 `json:"memory"` // bytes
	MemRequest float64 `json:"memRequest"`
	MemLimit   float64 `json:"memLimit"`
	Restarts   float64 `json:"restarts"`  // last hour
	OOMKilled  int     `json:"oomKilled"` // pods whose last container termination was an OOM kill
	Alerts     int     `json:"alerts"`    // firing
}

func (s *Stats) add(p *PodStats) {
	s.Pods++
	if p.Ready {
		s.Ready++
	}
	s.CPU += p.CPU
	s.CPURequest += p.CPURequest
	s.CPULimit += p.CPULimit
	s.Memory += p.Memory
	s.MemRequest += p.MemRequest
	s.MemLimit += p.MemLimit
	s.Restarts += p.Restarts
	if p.OOMKilled {
		s.OOMKilled++
	}
}

type WorkloadStats struct {
	Workload
	Stats
}

// AppAlert is an alert that concerns the application.
type AppAlert struct {
	Alert
	// pod, workload, or namespace (the alert names one of the app's
	// namespaces but no workload or pod: it may concern other apps too).
	Level    string `json:"level"`
	Workload string `json:"workload,omitempty"` // Workload.ID()
}

type Summary struct {
	Totals    Stats           `json:"totals"`
	Workloads []WorkloadStats `json:"workloads"`
	Alerts    []AppAlert      `json:"alerts"`
}

// Summarize picks the application's pods and alerts out of a cluster snapshot.
func Summarize(snap *Snapshot, scope Scope) Summary {
	byID := map[string]*WorkloadStats{}
	out := Summary{Workloads: []WorkloadStats{}, Alerts: []AppAlert{}}
	for _, w := range scope.Workloads {
		byID[w.ID()] = &WorkloadStats{Workload: w}
	}
	keys := make([]PodKey, 0, len(snap.Pods))
	for k := range snap.Pods {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Pod < keys[j].Pod })
	for _, k := range keys {
		w, ok := Assign(scope.Workloads, k.Namespace, k.Pod)
		if !ok {
			continue
		}
		p := snap.Pods[k]
		byID[w.ID()].Stats.add(p)
		out.Totals.add(p)
	}
	for _, a := range AlertsFor(snap.Alerts, scope) {
		out.Alerts = append(out.Alerts, a)
		if a.State == "firing" {
			out.Totals.Alerts++
			if ws := byID[a.Workload]; ws != nil {
				ws.Alerts++
			}
		}
	}
	for _, w := range scope.Workloads {
		out.Workloads = append(out.Workloads, *byID[w.ID()])
	}
	return out
}

// Alert labels that name a workload, by kube-state-metrics convention.
var workloadLabels = map[string]string{
	"deployment":  "Deployment",
	"statefulset": "StatefulSet",
	"daemonset":   "DaemonSet",
	"replicaset":  "ReplicaSet",
	"job_name":    "Job",
	"cronjob":     "CronJob",
	"rollout":     "Rollout",
}

// AlertsFor keeps the alerts about the scope: in one of its namespaces, and
// about one of its pods or workloads when the alert names one.
func AlertsFor(alerts []Alert, scope Scope) []AppAlert {
	nss := map[string]bool{}
	for _, n := range scope.Namespaces {
		nss[n] = true
	}
	var out []AppAlert
	for _, a := range alerts {
		ns := a.Labels["namespace"]
		if !nss[ns] {
			continue
		}
		if pod := a.Labels["pod"]; pod != "" {
			if w, ok := Assign(scope.Workloads, ns, pod); ok {
				out = append(out, AppAlert{Alert: a, Level: "pod", Workload: w.ID()})
			}
			continue
		}
		named, matched := false, false
		for label, kind := range workloadLabels {
			name := a.Labels[label]
			if name == "" {
				continue
			}
			named = true
			for _, w := range scope.Workloads {
				if w.Namespace == ns && w.Name == name && w.Kind == kind {
					out = append(out, AppAlert{Alert: a, Level: "workload", Workload: w.ID()})
					matched = true
					break
				}
			}
			if !matched && kind == "ReplicaSet" {
				// A ReplicaSet of a managed Deployment: "<deployment>-<hash>".
				for _, w := range scope.Workloads {
					if (w.Kind == "Deployment" || w.Kind == "Rollout") && w.Namespace == ns && hasHashSuffix(name, w.Name) {
						out = append(out, AppAlert{Alert: a, Level: "workload", Workload: w.ID()})
						matched = true
						break
					}
				}
			}
			if matched {
				break
			}
		}
		if !named {
			out = append(out, AppAlert{Alert: a, Level: "namespace"})
		}
	}
	return out
}

func hasHashSuffix(rs, deployment string) bool {
	if len(rs) <= len(deployment)+1 || rs[:len(deployment)+1] != deployment+"-" {
		return false
	}
	for _, c := range rs[len(deployment)+1:] {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
