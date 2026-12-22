#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

(cd "$ROOT/ui" && npm run package)
# The installer matches the filename exactly, without a binary-mode marker.
(cd "$ROOT/ui/dist" && printf '%s  %s\n' \
  "$(sha256sum < extension-thanos.tar | cut -d' ' -f1)" extension-thanos.tar > checksums.txt)
(cd "$ROOT/ui/dist" && sha256sum -c checksums.txt)
