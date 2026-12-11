#!/usr/bin/env bash
# Expose the Argo CD UI on http://localhost:${PORT:-8080} and Thanos Query on
# http://localhost:${THANOS_PORT:-9090}. Reconnects when argocd-server
# restarts (e.g. after hack/ui.sh).
source "$(dirname "$0")/common.sh"
set +e
PORT="${PORT:-8080}"
THANOS_PORT="${THANOS_PORT:-9090}"
echo "Argo CD UI: http://localhost:$PORT  Thanos: http://localhost:$THANOS_PORT  (Ctrl+C to stop)"
echo "User: admin   Password: $(k -n "$NS" get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d)"
(while true; do k -n "$MON" port-forward svc/thanos-query "$THANOS_PORT:9090" >/dev/null; sleep 2; done) &
trap 'kill %1 2>/dev/null' EXIT
while true; do
  k -n "$NS" port-forward svc/argocd-server "$PORT:80"
  echo "port-forward stopped, reconnecting in 2s..."
  sleep 2
done
