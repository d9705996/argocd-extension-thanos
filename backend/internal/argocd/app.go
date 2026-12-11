// Package argocd reads the Application an extension request is made for.
package argocd

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/kazmkorkmaz/argocd-extension-thanos/backend/internal/kube"
)

type Resource struct {
	Group     string `json:"group"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// History is one entry of status.history: a sync that was applied.
type History struct {
	ID              int64      `json:"id"`
	Revision        string     `json:"revision"`
	Revisions       []string   `json:"revisions"`
	DeployedAt      time.Time  `json:"deployedAt"`
	DeployStartedAt *time.Time `json:"deployStartedAt"`
	InitiatedBy     struct {
		Username  string `json:"username"`
		Automated bool   `json:"automated"`
	} `json:"initiatedBy"`
}

// Started is when the sync began (deployStartedAt, else deployedAt).
func (h History) Started() time.Time {
	if h.DeployStartedAt != nil && !h.DeployStartedAt.IsZero() {
		return *h.DeployStartedAt
	}
	return h.DeployedAt
}

// Rev is the revision, or the first of a multi-source application's.
func (h History) Rev() string {
	if h.Revision != "" {
		return h.Revision
	}
	if len(h.Revisions) > 0 {
		return h.Revisions[0]
	}
	return ""
}

type Destination struct {
	Server    string `json:"server"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

type Application struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Spec struct {
		Destination Destination `json:"destination"`
	} `json:"spec"`
	Status struct {
		Resources []Resource `json:"resources"`
		History   []History  `json:"history"`
	} `json:"status"`
}

// ParseAppHeader parses the Argocd-Application-Name header ("<namespace>:<name>").
func ParseAppHeader(v string) (namespace, name string, err error) {
	ns, n, ok := strings.Cut(v, ":")
	if !ok || ns == "" || n == "" {
		return "", "", fmt.Errorf("invalid Argocd-Application-Name header %q, want <namespace>:<name>", v)
	}
	return ns, n, nil
}

func Get(ctx context.Context, g kube.Getter, namespace, name string) (*Application, error) {
	var app Application
	path := "/apis/argoproj.io/v1alpha1/namespaces/" + url.PathEscape(namespace) + "/applications/" + url.PathEscape(name)
	if err := g.Get(ctx, path, &app); err != nil {
		return nil, err
	}
	return &app, nil
}

// Key is "<namespace>/<name>".
func (a *Application) Key() string { return a.Metadata.Namespace + "/" + a.Metadata.Name }

// Namespaces returns the namespaces the app deploys into (sorted, unique).
func (a *Application) Namespaces() []string {
	set := map[string]bool{}
	if a.Spec.Destination.Namespace != "" {
		set[a.Spec.Destination.Namespace] = true
	}
	for _, r := range a.Status.Resources {
		if r.Namespace != "" {
			set[r.Namespace] = true
		}
	}
	out := make([]string, 0, len(set))
	for ns := range set {
		out = append(out, ns)
	}
	sort.Strings(out)
	return out
}

// Syncs returns the sync history, newest first.
func (a *Application) Syncs() []History {
	out := append([]History(nil), a.Status.History...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}
