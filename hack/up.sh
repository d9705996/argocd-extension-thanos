#!/usr/bin/env bash
# Create the whole local environment: minikube + kube-prometheus-stack (with a
# Thanos sidecar) + Thanos Query + Argo CD + extension + demo apps.
source "$(dirname "$0")/common.sh"

if ! minikube -p "$PROFILE" status >/dev/null 2>&1; then
  log "Starting minikube profile '$PROFILE' (current kubectl context is left unchanged)"
  minikube start -p "$PROFILE" --driver=docker --cpus=4 --memory=5000 --keep-context
fi

log "Installing kube-prometheus-stack (Prometheus + Thanos sidecar, kube-state-metrics)"
h upgrade --install kube-prometheus-stack kube-prometheus-stack --repo https://prometheus-community.github.io/helm-charts \
  $(version_flag "$KPS_CHART_VERSION") \
  -n "$MON" --create-namespace -f "$ROOT/deploy/local/kube-prometheus-stack-values.yaml" --wait --timeout 10m

log "Installing Thanos Query $THANOS_VERSION"
sed "s/THANOS_VERSION/$THANOS_VERSION/" "$ROOT/deploy/local/thanos-query.yaml" | k apply -f -
k -n "$MON" rollout status deploy/thanos-query --timeout=180s

# The UI ConfigMap must exist before argocd-server starts (its init container reads it).
"$ROOT/hack/ui.sh"

log "Installing Argo CD"
h upgrade --install argocd argo-cd --repo https://argoproj.github.io/argo-helm \
  $(version_flag "$ARGOCD_CHART_VERSION") \
  -n "$NS" --create-namespace -f "$ROOT/deploy/local/argocd-values.yaml" --wait --timeout 10m

"$ROOT/hack/backend.sh"

log "Applying demo applications and load generator"
k apply -f "$ROOT/deploy/local/demo/applications.yaml"
k apply -f "$ROOT/deploy/local/demo/loadgen.yaml"

log "Done"
echo "Admin password: $(k -n "$NS" get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d)"
echo "Open the UI:    bash hack/port-forward.sh   ->  http://localhost:8080 (user: admin), Thanos: http://localhost:9090"
echo "Charts fill in over the next minutes; Rightsizing and Sync impact get better with more history."
