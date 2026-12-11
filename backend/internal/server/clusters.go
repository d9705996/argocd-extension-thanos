package server

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/argocd"
)

// ErrUnmapped: the destination has no known cluster label value.
var ErrUnmapped = errors.New("cluster is not mapped to a Thanos cluster label")

// ClusterMap turns an Application destination into the value of the cluster
// external label in Thanos. Only the Application's own destination is used,
// never a request header.
type ClusterMap struct {
	Label      string          // external label naming the cluster; empty: single cluster
	LocalURLs  map[string]bool // how destinations refer to Argo CD's own cluster
	LocalNames map[string]bool
	LocalName  string
	// Destination name or server URL -> label value (CLUSTERS). Names not
	// listed use the Argo CD cluster name as label value.
	Values map[string]string
}

// Cluster is an application's cluster.
type Cluster struct {
	Name  string `json:"name"`  // as Argo CD names it
	Value string `json:"value"` // the cluster label value in Thanos
}

func (m ClusterMap) Resolve(d argocd.Destination) (Cluster, error) {
	local := (d.Server != "" && m.LocalURLs[d.Server]) || (d.Server == "" && d.Name != "" && m.LocalNames[d.Name])
	var name string
	switch {
	case local:
		name = m.LocalName
	case d.Name != "":
		name = d.Name
	case m.Values[d.Server] != "":
		v := m.Values[d.Server]
		return Cluster{Name: v, Value: v}, m.check(false)
	default:
		return Cluster{}, fmt.Errorf("%w: add %q to CLUSTERS (<server URL>=<label value>)", ErrUnmapped, d.Server)
	}
	if err := m.check(local); err != nil {
		return Cluster{}, err
	}
	v := m.Values[name]
	if v == "" && local {
		v = m.Values[d.Server]
	}
	if v == "" {
		v = name
	}
	return Cluster{Name: name, Value: v}, nil
}

// Without a cluster label all data is assumed to come from Argo CD's own
// cluster: applications elsewhere would show another cluster's numbers.
func (m ClusterMap) check(local bool) error {
	if m.Label == "" && !local {
		return fmt.Errorf("%w: CLUSTER_LABEL is empty, so only applications on Argo CD's own cluster are served", ErrUnmapped)
	}
	return nil
}

// ParseList turns a comma separated list into a set.
func ParseList(v string) map[string]bool {
	set := map[string]bool{}
	for _, u := range strings.Split(v, ",") {
		if u = strings.TrimSpace(u); u != "" {
			set[u] = true
		}
	}
	return set
}

// ParseMap parses "a=b,c=d". Keys may be URLs (the last "=" separates).
func ParseMap(v string) (map[string]string, error) {
	out := map[string]string{}
	for _, kv := range strings.Split(v, ",") {
		kv = strings.TrimSpace(kv)
		if kv == "" {
			continue
		}
		i := strings.LastIndex(kv, "=")
		if i <= 0 || i == len(kv)-1 {
			return nil, fmt.Errorf("invalid entry %q, want <key>=<value>", kv)
		}
		out[strings.TrimSpace(kv[:i])] = strings.TrimSpace(kv[i+1:])
	}
	return out, nil
}

// FirstName returns the alphabetically first name of a set, or def.
func FirstName(set map[string]bool, def string) string {
	if set[def] || len(set) == 0 {
		return def
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	return names[0]
}
