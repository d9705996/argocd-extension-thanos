#!/usr/bin/env bash
# Build the backend image inside minikube and (re)deploy it.
source "$(dirname "$0")/common.sh"

log "Building backend image inside minikube (runs go vet + tests)"
minikube -p "$PROFILE" image build -t thanos-argocd-backend:dev "$ROOT/backend"

log "Deploying backend"
# Keep the cluster mapping that hack/edge-cluster.sh set (apply resets it).
CLUSTERS_NOW="$(k -n "$NS" get deploy thanos-argocd-backend -o jsonpath='{.spec.template.spec.containers[0].env[?(@.name=="CLUSTERS")].value}' 2>/dev/null || true)"
k apply -f "$ROOT/deploy/backend.yaml"
# Demo panels for podinfo's HTTP metrics.
k -n "$NS" create configmap thanos-argocd-panels --from-file=panels.json="$ROOT/deploy/local/panels.json" \
  --dry-run=client -o yaml | k apply -f -
# deploy/backend.yaml points at the released image; use the local build.
k -n "$NS" set image deploy/thanos-argocd-backend backend=thanos-argocd-backend:dev
# "Open in Thanos" links go to the port-forward of hack/port-forward.sh.
k -n "$NS" set env deploy/thanos-argocd-backend \
  THANOS_URL=http://thanos-query.$MON.svc.cluster.local:9090 THANOS_UI_URL=http://localhost:9090 "CLUSTERS=$CLUSTERS_NOW"
k -n "$NS" rollout restart deploy/thanos-argocd-backend
k -n "$NS" rollout status deploy/thanos-argocd-backend --timeout=120s
