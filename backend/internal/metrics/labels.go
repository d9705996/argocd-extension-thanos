package metrics

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/thanos"
)

// Labels describes the Kubernetes dimensions used by a metrics source.
type Labels struct {
	Namespace string
	Pod       string
	Container string
}

func LabelsFor(style string) (Labels, error) {
	switch style {
	case "", "prometheus":
		return Labels{Namespace: "namespace", Pod: "pod", Container: "container"}, nil
	case "otel":
		return Labels{Namespace: "k8s_namespace_name", Pod: "k8s_pod_name", Container: "k8s_container_name"}, nil
	default:
		return Labels{}, fmt.Errorf("unknown K8S_LABEL_STYLE %q (expected prometheus or otel)", style)
	}
}

func (l Labels) defaults() Labels {
	if l.Namespace == "" {
		l.Namespace = "namespace"
	}
	if l.Pod == "" {
		l.Pod = "pod"
	}
	if l.Container == "" {
		l.Container = "container"
	}
	return l
}

// RewriteBuiltIn changes identifiers in built-in PromQL without altering
// quoted matcher values. Custom expressions are authored for the source.
func (l Labels) RewriteBuiltIn(expr string) string {
	l = l.defaults()
	names := map[string]string{"namespace": l.Namespace, "pod": l.Pod, "container": l.Container}
	var out strings.Builder
	for i := 0; i < len(expr); {
		if expr[i] == '"' || expr[i] == '\'' || expr[i] == '`' {
			quote := expr[i]
			start := i
			i++
			for i < len(expr) {
				if expr[i] == '\\' && quote != '`' && i+1 < len(expr) {
					i += 2
				} else if expr[i] == quote {
					i++
					break
				} else {
					i++
				}
			}
			out.WriteString(expr[start:i])
			continue
		}
		if identifierByte(expr[i]) {
			start := i
			for i < len(expr) && identifierByte(expr[i]) {
				i++
			}
			word := expr[start:i]
			if replacement, ok := names[word]; ok {
				out.WriteString(replacement)
			} else {
				out.WriteString(word)
			}
			continue
		}
		out.WriteByte(expr[i])
		i++
	}
	return out.String()
}

func identifierByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == ':'
}

// NormalizeLabels lets the rest of the backend consume either label style.
func (l Labels) NormalizeLabels(m map[string]string) {
	l = l.defaults()
	names := map[string]string{"namespace": l.Namespace, "pod": l.Pod, "container": l.Container}
	if l.Namespace == "k8s_namespace_name" {
		for canonical, source := range map[string]string{
			"deployment": "k8s_deployment_name", "statefulset": "k8s_statefulset_name",
			"daemonset": "k8s_daemonset_name", "replicaset": "k8s_replicaset_name",
			"job_name": "k8s_job_name", "cronjob": "k8s_cronjob_name",
		} {
			names[canonical] = source
		}
	}
	for canonical, source := range names {
		if v := m[source]; v != "" {
			m[canonical] = v
		}
	}
}

func (l Labels) normalized(m map[string]string) map[string]string {
	copy := make(map[string]string, len(m))
	for k, v := range m {
		copy[k] = v
	}
	l.NormalizeLabels(copy)
	return copy
}

type labelQuerier struct {
	Querier
	labels Labels
}

func WithLabels(q Querier, labels Labels) Querier {
	return &labelQuerier{Querier: q, labels: labels}
}

func (q *labelQuerier) Query(ctx context.Context, expr string, t time.Time) ([]thanos.Sample, []string, error) {
	samples, warnings, err := q.Querier.Query(ctx, expr, t)
	samples = append([]thanos.Sample(nil), samples...)
	for i := range samples {
		samples[i].Metric = q.labels.normalized(samples[i].Metric)
	}
	return samples, warnings, err
}

func (q *labelQuerier) QueryRange(ctx context.Context, expr string, start, end time.Time, step time.Duration) ([]thanos.Series, []string, error) {
	series, warnings, err := q.Querier.QueryRange(ctx, expr, start, end, step)
	series = append([]thanos.Series(nil), series...)
	for i := range series {
		series[i].Metric = q.labels.normalized(series[i].Metric)
	}
	return series, warnings, err
}

func (q *labelQuerier) Get(ctx context.Context, path string, params url.Values, out any) ([]string, error) {
	return q.Querier.Get(ctx, path, params, out)
}
