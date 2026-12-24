<p align="center">
  <img src="docs/logo.svg" alt="argocd-extension-thanos logo" width="120">
</p>

<h1 align="center">argocd-extension-thanos</h1>

<p align="center">Thanos metrics, alerts, sync impact and rightsizing inside the Argo CD UI.</p>

> Community project, not affiliated with the Argo or Thanos projects.

![Metrics page](docs/screenshots/fleet.png)

Shows what your applications do at runtime, from Thanos (or any Prometheus-compatible API), next to what Argo CD deployed:

- **Status panel** item on every application: current CPU, memory and firing alerts. Click it to open a flyout with the full metrics view.
- **"Metrics" tab** on Deployments, StatefulSets, DaemonSets, Jobs, CronJobs, Argo Rollouts and Pods: charts for that workload or pod, per pod or in total, with its requests and limits as reference lines.
- **"Metrics" application view** (chart icon in the view switcher):
  - *Overview:* pods ready, CPU and memory against requests and limits, restarts and OOM kills, firing alerts; a workload table; charts for every panel (CPU, memory, CPU throttling, restarts, network, plus your own), by workload or by pod, from 1 hour to 30 days, with **every sync marked on the time axis**. "Open in Thanos" opens a chart's query in the Thanos UI.
  - *Sync impact:* for each of the last syncs, compares a window before the sync started with the same window after it finished (CPU, memory, throttling, restarts, firing alerts and any custom panel, e.g. error rate or latency) and flags regressions.
  - *Alerts:* the application's firing and pending alerts, with summary and runbook, and a firing history next to the syncs.
  - *Rightsizing:* p95 and peak CPU and memory per container over up to 30 days (where Thanos' long retention pays off) against requests and limits: over- and under-provisioned containers, missing requests, OOM risk, the requests you could release, and a copyable `resources:` block.
  - *Thanos:* which cluster label value the application maps to, whether Thanos has data for it, and the health and time coverage of every store endpoint.
- **"Metrics" page** in the left navigation, across every application the user can see: healthy applications, a *Needs attention* list (firing alerts, OOM kills, memory near the limit, unready pods, restarts, missing requests; worst first), every cluster side by side (click one to filter), top consumers, every alert, unused requested capacity per application, and the Thanos store status. Cluster, project and search filters are kept in the URL.

The Metrics page's **Efficiency** tab can download a JSON rightsizing report for all applications matching the filters when generation starts, using a choice of 24 hours, 7, 14 or 30 days. It makes a separate, authorized rightsizing request for each application, so large fleets and long ranges can take time; leaving the tab cancels generation. The report records its schema version, generation time, filters, range, units and each application's identity, cluster, status and complete rightsizing response (including its measurement time, rows and warnings). Failed requests are recorded as errors rather than omitted. Values are CPU cores and memory bytes; savings are estimated across current pods, assuming at least one pod. Responses may be cached for up to five minutes. A successful response with no rows means no container data was returned, not that the application is right-sized.

For a cluster-filtered report, applications with failed summaries are matched using their destinations, cluster registrations and successful summaries. If membership cannot be determined, the report includes the application with `clusterMatch: "unknown"`; it may belong to another cluster and needs review.

The report is input for review, not an instruction to apply changes: it uses the same usage-based recommendations as the application view, which cannot account for short startup peaks or application-specific requirements. Inspect failures, warnings and `no-data` verdicts before acting.

| Application overview, syncs on the time axis | Sync impact |
| --- | --- |
| ![Overview](docs/screenshots/overview.png) | ![Sync impact](docs/screenshots/sync-impact.png) |
| **Alerts, from a second cluster** | **Rightsizing** |
| ![Alerts](docs/screenshots/alerts.png) | ![Rightsizing](docs/screenshots/rightsizing.png) |
| **Resource tab, per pod** | **Thanos stores, two clusters** |
| ![Resource tab](docs/screenshots/resource-tab.png) | ![Thanos](docs/screenshots/thanos.png) |

Argo CD always appends extension pages to the end of the navigation; the position can't be chosen.

```
browser ──► argocd-server ──(proxy extension, RBAC checked)──► thanos-argocd-backend ──► Thanos Query
            /extensions/thanos/api/v1/...                       reads the Application       (PromQL)
```

Why a backend: Thanos usually holds every cluster's metrics. The browser never sends PromQL. The backend reads the `Application` named in the `Argocd-Application-Name` header and builds queries using the application's cluster (label value), namespaces and pods. Operators must treat custom panels as trusted configuration, as described in the security model below.

## How applications map to metrics

- **Cluster:** Thanos tells clusters apart by an external label (`CLUSTER_LABEL`, default `cluster`). The backend takes the application's own `spec.destination` (never a request header) and uses the Argo CD cluster name as label value, unless `CLUSTERS` says otherwise: `CLUSTERS="in-cluster=prod-eu,https://10.0.0.9:6443=edge-1"`. Destinations given by server URL need an entry, except Argo CD's own cluster. With `CLUSTER_LABEL=""` the backend serves Argo CD's own cluster only.
- **Namespaces:** the destination namespace and those of the managed resources.
- **Pods:** matched to the managed workloads by the names Kubernetes generates (`<deployment>-<hash>-<id>`, `<statefulset>-<n>`, ...). The same patterns limit every query (`pod=~"..."`).
- **Alerts:** `ALERTS` series in the application's namespaces that name one of its pods or workloads (`pod`, `deployment`, `statefulset`, ... labels), plus namespace-wide ones (marked as such: they may concern other applications in the namespace). Summary, description and runbook come from Thanos Query's rules API when its stores expose rules; the start time from `ALERTS_FOR_STATE`.

The built-in panels use cAdvisor and kube-state-metrics, as [kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack) scrapes them.

Queries ask Thanos for deduplication (`dedup=true`), partial responses (`partial_response=true`, shown as "partial data") and downsampled data where it fits (`max_source_resolution=auto`). Against plain Prometheus or Mimir these parameters are ignored and the Thanos tab says the stores endpoint is unavailable.

### Mimir and OpenTelemetry labels

For Mimir using OpenTelemetry Kubernetes label names and Grafana-managed alert state history, set:

```text
K8S_LABEL_STYLE=otel
CLUSTER_LABEL=k8s_cluster_name
ALERT_SOURCE=grafana
```

The built-in queries then use `k8s_namespace_name`, `k8s_pod_name` and `k8s_container_name`. Custom panel expressions must use the source's actual label names; `$scope` and `$pods` supply the configured selectors. The defaults remain `K8S_LABEL_STYLE=prometheus` (`namespace`, `pod`, `container`) and `ALERT_SOURCE=prometheus`.

The Grafana alert source reads `GRAFANA_ALERTS` state-history metrics. Current alerts include active `alerting` and `pending` instances; firing history and sync impact include `alerting` only. Samples must have value 1. No Data and Error states are not presented as firing conditions. Queries only cover alerts carrying the selected cluster and application namespace labels; clusterless and namespaceless alerts are not shown. Start times, annotations and runbook links are not available from this metric. Missing samples cannot establish that state-history remote write is healthy; a missing sync-impact result is not reported as zero.

### Custom panels

Add charts with a ConfigMap (`thanos-argocd-panels`, key `panels.json`, mounted at `PANELS_FILE`):

```json
{
  "panels": [
    {
      "id": "http-errors",
      "title": "HTTP 5xx ratio",
      "unit": "percent",
      "agg": "max",
      "impact": true,
      "better": "lower",
      "expr": "(sum by (namespace, pod) (rate(http_requests_total{$scope,$pods,code=~\"5..\"}[$rate])) or 0 * sum by (namespace, pod) (rate(http_requests_total{$scope,$pods}[$rate]))) / sum by (namespace, pod) (rate(http_requests_total{$scope,$pods}[$rate]))"
    }
  ]
}
```

- Ratios: a series with no samples is missing, not 0. Write `(errors or 0 * total) / total` (as above), so a pod without errors shows 0% and Sync impact can say "improved".
- `expr` returns one series per pod (`by (namespace, pod)`, or `by (k8s_namespace_name, k8s_pod_name)` with `K8S_LABEL_STYLE=otel`); the backend groups them by workload with `agg` (`sum`, `max` or `avg`). Series without a pod label are shown as they are.
- Placeholders: `$scope` (cluster and namespace matchers, **required** in every expression), `$pods` (the application's or selected workload's pods), `$rate` (a `rate()` window suited to the step), `$window` (sync impact window), `$app` (application name).
- `unit`: `cores`, `bytes`, `Bps`, `reqps`, `seconds`, `percent` (0..1) or `count`.
- `impact: true` adds the panel to Sync impact; `better` (`lower` / `higher`) decides what counts as a regression. `impactExpr` replaces the default (`avg_over_time(<agg>(expr)[$window:])`) when an average of the chart is not the right number (ratios, quantiles).
- A panel with a built-in id (`cpu`, `memory`, ...) replaces it; `"replaceDefaults": true` drops the built-ins.

`deploy/local/panels.json` has request rate, 5xx ratio and p95 latency panels for [podinfo](https://github.com/stefanprodan/podinfo).

## Layout

| Path | What |
| --- | --- |
| `ui/` | TypeScript + React UI extension, built with webpack into `ui/dist/resources/thanos/extension-thanos.js` (no chart library: SVG) |
| `backend/` | Go service with no dependencies beyond the standard library, plus `Dockerfile` (runs vet and tests) |
| `deploy/backend.yaml` | Backend Deployment, Service, RBAC, panels ConfigMap, NetworkPolicy |
| `deploy/local/` | Helm values, Thanos Query, demo panels, apps and load generator for the local environment; `edge/` for the second cluster |
| `hack/` | Local environment scripts (bash; on Windows run them from Git Bash) |
| `docs/` | Logo, social preview image, screenshots |

## Local development

Requirements: Docker, minikube, kubectl, helm, Node 20+. Go is optional, because the image build compiles and tests the backend.

```bash
bash hack/up.sh            # minikube profile "thanos-ext" + kube-prometheus-stack (Thanos sidecar) + Thanos Query + Argo CD + extension + demo apps
bash hack/port-forward.sh  # Argo CD http://localhost:8080 (admin, password printed), Thanos http://localhost:9090
```

> **Windows:** in PowerShell, `bash` usually starts **WSL**, which has neither kubectl nor the `thanos-ext` context. Run the `.sh` scripts from **Git Bash**, or in PowerShell use `& "C:\Program Files\Git\bin\bash.exe" hack/up.sh`. To open the UI from PowerShell: `.\hack\port-forward.ps1` (it also prints the admin password).

The scripts always pass `--context thanos-ext` and start minikube with `--keep-context`, so your current kubectl context is not changed. Thanos Query's version is `THANOS_VERSION` (default v0.37.2).

The demo apps: `podinfo` (two replicas, a CPU request far above its use, so Rightsizing has something to say), `podinfo-faulty` (random errors and delays) and `guestbook`; `loadgen` sends them traffic. Charts fill in over the first minutes; Rightsizing and Sync impact get more useful with more history. Change a value of an app (e.g. `replicaCount`) and sync to see a sync marker and its impact.

Iterating:

```bash
bash hack/ui.sh       # rebuild the UI bundle, update the ConfigMap, restart argocd-server
bash hack/backend.sh  # rebuild the backend image in minikube and roll it out
bash hack/down.sh     # delete the minikube profiles
```

### A second cluster

```bash
bash hack/edge-cluster.sh   # after up.sh: a second minikube ("thanos-ext-edge"), registered in Argo CD as edge-1
```

It is set up the way a remote cluster is in production: its own Prometheus with a Thanos sidecar and external label `cluster: edge-1`, exposed on a NodePort that the main cluster's Thanos Query adds as an endpoint, and an Argo CD cluster secret with a service account token. The backend gets no access to it. Two apps run there:

- `podinfo-edge` names its destination (`name: edge-1`), so the backend uses that name as the label value with no configuration;
- `podinfo-oom` addresses the cluster by URL, mapped through `CLUSTERS=https://<edge IP>:8443=edge-1`. Its memory limit is too small, so it is OOM-killed and crash-loops: restarts, OOM kills and, after about 15 minutes, `KubePodCrashLooping` alerts from the edge cluster's rules.

The Metrics page then has two clusters in its filter, and Thanos > Stores two sidecars. The second cluster needs about 2 GB more memory for Docker. If the main node restarts it loses its link to the edge network: rerun the script.

Backend tests without Go installed:

```bash
docker run --rm -v "$PWD/backend:/src" -w /src golang:1.25-alpine go test ./...
```

## Installation

Needs Thanos Query (or Query Frontend) reachable from the Argo CD namespace, with cAdvisor and kube-state-metrics data and a cluster external label per cluster. Step 2 uses the Argo CD Helm chart; the equivalent ConfigMap changes are listed below it.

**1. Backend** (into the `argocd` namespace):

```bash
kubectl apply -k "https://github.com/d9705996/argocd-extension-thanos//deploy?ref=v0.1.0"
kubectl -n argocd set env deploy/thanos-argocd-backend \
  THANOS_URL=http://thanos-query.monitoring.svc:9090 \
  CLUSTERS="https://10.0.0.9:6443=edge-1"      # only where the label value is not the Argo CD cluster name
```

This installs a Deployment, Service, NetworkPolicy, an empty panels ConfigMap and a ClusterRole that can only `get` Argo CD Applications. Other settings (see `deploy/backend.yaml`): `CLUSTER_LABEL`, `THANOS_UI_URL` (for "Open in Thanos" links), `THANOS_HEADERS` (e.g. `THANOS-TENANT=team-a` or `X-Scope-OrgID=team-a`), `THANOS_TOKEN_FILE`, `THANOS_CA_FILE`, `SNAPSHOT_TTL` (default 20s), `THANOS_TIMEOUT` (30s), `THANOS_MAX_CONCURRENT` (8). If Argo CD runs in another namespace, change `namespace` in `deploy/backend.yaml`.

**2. Argo CD:** merge [`deploy/argocd-values.yaml`](deploy/argocd-values.yaml) into your Argo CD Helm values and upgrade:

```bash
helm upgrade argocd argo/argo-cd -n argocd -f your-values.yaml -f argocd-values.yaml
```

It enables the proxy extension, points `thanos` at the backend, grants `extensions, invoke, thanos` to `role:admin` and `role:readonly` (adjust to your roles), and installs the UI bundle from the GitHub release with its checksum.

Without Helm, make the same changes by hand:
- `argocd-cmd-params-cm`: `server.enable.proxy.extension: "true"`
- `argocd-cm`: the `extension.config` block from `argocd-values.yaml`
- `argocd-rbac-cm`: `p, <role>, extensions, invoke, thanos, allow`
- UI bundle: extract [`extension-thanos.tar`](https://github.com/d9705996/argocd-extension-thanos/releases) into `/tmp/extensions/` of argocd-server (for example with an init container running [argocd-extension-installer](https://github.com/argoproj-labs/argocd-extension-installer)).

Reload the Argo CD UI: applications get a Metrics status panel, view and resource tab, and the sidebar a "Metrics" page.

## Performance

- **Current values** (status panel, overview, the global page) come from one snapshot per cluster: 11 queries every 20 s (`SNAPSHOT_TTL`), grouped by namespace and pod, shared by every application on the cluster. The global page makes one proxy call per application (12 at a time) to keep Argo CD's per-application RBAC, but they cost no extra Thanos queries.
- **Charts** are one range query per panel (~240 points), refreshed every minute for ranges up to 6 hours.
- **Sync impact** runs two instant queries per impact panel and sync (last 5 syncs); finished comparisons are cached.
- **Rightsizing** runs 8 subqueries over the range, cached for 5 minutes. Over 30 days they read downsampled data where Thanos has it.

## Releasing (maintainers)

Run `node hack/release-version.js update v1.2.3`, review and merge the version updates, then tag the merged commit with the same version and push the tag. The release workflow validates versions and tests, builds the multi-architecture backend image, and publishes the UI archive and checksum together.

The backend package on ghcr.io must be public for unauthenticated pulls. For local builds, `bash hack/release.sh v0.1.0` builds the image and UI without publishing them.

## Security model

Argo CD authenticates the user and checks `get` on the application and `invoke` on the `thanos` extension before it forwards a request. The backend then:

- serves only the application named in the header, read from the cluster, and resolves its cluster from the Application's destination;
- builds queries from built-in panels or operator-supplied custom panel expressions: the user picks a panel, a range and optionally one of the application's workloads or pods (anything else is rejected with 403), never PromQL;
- loads a shared cluster-wide snapshot and filters the response by the application's namespaces and workloads. Built-in chart and history queries use the application's cluster label value and namespaces and, where applicable, pod name patterns. Custom panel expressions are trusted operator configuration: the startup check only verifies that `$scope` appears, not that every selector uses it or that the expression is confined to that scope. Namespace-wide alerts and pods of other workloads with matching generated names in the same namespaces are also scoping limits;
- returns Thanos infrastructure metadata (store endpoints, their external labels and time ranges, cluster label values) to anyone who may invoke the extension for at least one application;
- needs no Kubernetes access beyond `get` on Applications, and no credentials for other clusters;
- trusts the `Argocd-*` headers, so it **must only be reachable from argocd-server**. The included NetworkPolicy enforces this when your CNI supports it.

## Limitations / next steps

- Pods are matched by generated names; workloads that create pods with other names (operators, custom controllers) are not covered.
- Where the container runtime reports cAdvisor usage only per pod (no `container` label, e.g. cri-dockerd on cgroup v2 as in the local minikube), charts and the summary fall back to the pod cgroup; Rightsizing can then size only single-container pods, and the network panels may stay empty.
- Rightsizing suggests requests from usage only; it does not know about startup peaks shorter than the subquery resolution (5 minutes and more).
- Sync impact compares averages of two windows; it does not separate the sync from traffic changes at the same time. Long windows on busy apps are more reliable.
- Not yet tested against Thanos Query Frontend with sharding or multi-tenant Receive. Mimir compatibility depends on the deployment's metric and alert-state label conventions.

## License

[Apache License 2.0](LICENSE).
