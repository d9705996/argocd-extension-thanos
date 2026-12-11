#!/usr/bin/env bash
# LOCAL DEMO: a second, separate cluster ("edge-1") next to the main one, set
# up the way a remote cluster is in production:
#   - its own Prometheus + Thanos sidecar, with external label cluster=edge-1;
#   - the main cluster's Thanos Query reads that sidecar over gRPC;
#   - Argo CD (in the main cluster) deploys to it with a service account token.
# The extension backend gets no access to edge-1 at all: it reads the metrics
# from Thanos and the Applications from the main cluster.
#
# Run after hack/up.sh. Safe to rerun (e.g. after a restart changed IPs).
# Uses a cluster-admin service account token: never do this against a real cluster.
source "$(dirname "$0")/common.sh"

EDGE_PROFILE="${EDGE_PROFILE:-$PROFILE-edge}"
EDGE_NAME=edge-1      # Argo CD cluster name and cluster label value
ek() { kubectl --context "$EDGE_PROFILE" "$@"; }

if ! minikube -p "$EDGE_PROFILE" status >/dev/null 2>&1; then
  log "Starting minikube profile '$EDGE_PROFILE' (current kubectl context is left unchanged)"
  minikube start -p "$EDGE_PROFILE" --driver=docker --cpus=2 --memory=2200 --keep-context
fi

# Each minikube profile has its own Docker network. Attach the main node to the
# edge network so the main cluster (Argo CD, Thanos Query) can reach the edge
# node's API server and sidecar NodePort, like a route between two sites.
EDGE_IP="$(minikube -p "$EDGE_PROFILE" ip)"
if ! docker inspect "$PROFILE" --format '{{json .NetworkSettings.Networks}}' | grep -q "\"$EDGE_PROFILE\""; then
  log "Connecting the '$PROFILE' node to the '$EDGE_PROFILE' network"
  docker network connect "$EDGE_PROFILE" "$PROFILE"
fi

log "Installing kube-prometheus-stack on $EDGE_NAME (external label cluster=$EDGE_NAME)"
helm --kube-context "$EDGE_PROFILE" upgrade --install kube-prometheus-stack kube-prometheus-stack \
  --repo https://prometheus-community.github.io/helm-charts $(version_flag "$KPS_CHART_VERSION") \
  -n "$MON" --create-namespace -f "$ROOT/deploy/local/edge/kube-prometheus-stack-values.yaml" --wait --timeout 10m

log "Adding the $EDGE_NAME sidecar ($EDGE_IP:30901) to Thanos Query"
# Replace any earlier edge endpoint (the IP can change), keep the rest.
ARGS="$(k -n "$MON" get deploy thanos-query -o jsonpath='{range .spec.template.spec.containers[0].args[*]}{@}{"\n"}{end}' | grep -v ':30901$')"
JSON="$( { printf '%s\n' "$ARGS"; echo "--endpoint=$EDGE_IP:30901"; } | sed 's/.*/"&"/' | paste -sd, -)"
k -n "$MON" patch deploy thanos-query --type=json \
  -p "[{\"op\":\"replace\",\"path\":\"/spec/template/spec/containers/0/args\",\"value\":[$JSON]}]"
k -n "$MON" rollout status deploy/thanos-query --timeout=180s

log "Service account for Argo CD on $EDGE_NAME"
ek -n kube-system create serviceaccount argocd-manager --dry-run=client -o yaml | ek apply -f -
ek create clusterrolebinding argocd-manager --clusterrole=cluster-admin --serviceaccount=kube-system:argocd-manager \
  --dry-run=client -o yaml | ek apply -f -
ek apply -f - <<EOT
apiVersion: v1
kind: Secret
metadata:
  name: argocd-manager-token
  namespace: kube-system
  annotations:
    kubernetes.io/service-account.name: argocd-manager
type: kubernetes.io/service-account-token
EOT
TOKEN=""
for _ in $(seq 1 30); do
  TOKEN="$(ek -n kube-system get secret argocd-manager-token -o jsonpath='{.data.token}' | base64 -d)"
  [ -n "$TOKEN" ] && break
  sleep 1
done
CA="$(ek -n kube-system get secret argocd-manager-token -o jsonpath='{.data.ca\.crt}')"
SERVER="https://$EDGE_IP:8443"

log "Registering $EDGE_NAME ($SERVER) in Argo CD"
k apply -f - <<EOT
apiVersion: v1
kind: Secret
metadata:
  name: cluster-$EDGE_NAME
  namespace: $NS
  labels:
    argocd.argoproj.io/secret-type: cluster
type: Opaque
stringData:
  name: $EDGE_NAME
  server: $SERVER
  config: |
    {"bearerToken": "$TOKEN", "tlsClientConfig": {"caData": "$CA"}}
EOT
# The old single-cluster demo registered the main cluster again as edge-demo.
k -n "$NS" delete secret cluster-edge-demo --ignore-not-found

log "Mapping the $EDGE_NAME API server URL to its cluster label value"
# Apps that name their destination (edge-1) need nothing; this is for apps
# that address the cluster by URL.
k -n "$NS" set env deploy/thanos-argocd-backend "CLUSTERS=$SERVER=$EDGE_NAME"
k -n "$NS" rollout status deploy/thanos-argocd-backend --timeout=120s

log "Demo applications on $EDGE_NAME and a load generator there"
sed "s#EDGE_SERVER#$SERVER#" "$ROOT/deploy/local/edge/applications.yaml" | k apply -f -
sed -e 's#http://podinfo.podinfo:9898#http://podinfo-edge.podinfo-edge:9898#g' \
    -e '/podinfo-faulty/d' "$ROOT/deploy/local/demo/loadgen.yaml" | ek apply -f -

log "Done"
echo "Argo CD: Settings > Clusters lists $EDGE_NAME; apps podinfo-edge and podinfo-oom run there."
echo "Thanos (http://localhost:9090) > Stores shows a second sidecar with cluster=$EDGE_NAME."
echo "The Metrics page's cluster filter now has in-cluster and $EDGE_NAME."
