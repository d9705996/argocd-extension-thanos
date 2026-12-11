#!/usr/bin/env bash
# Delete the local minikube profiles (only this extension's: main and edge).
source "$(dirname "$0")/common.sh"
EDGE_PROFILE="${EDGE_PROFILE:-$PROFILE-edge}"
if minikube -p "$EDGE_PROFILE" status >/dev/null 2>&1; then
  minikube delete -p "$EDGE_PROFILE"
fi
minikube delete -p "$PROFILE"
