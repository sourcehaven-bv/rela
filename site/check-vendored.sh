#!/usr/bin/env bash
# Fails when the vendored mermaid differs from the frontend's locked version.
set -euo pipefail
cd "$(dirname "$0")/.."
locked=$(jq -r '.packages["node_modules/mermaid"].version' frontend/package-lock.json)
vendored=$(awk 'NR==1 {print $2}' site/theme/assets/js/VENDORED)
if [[ "$locked" != "$vendored" ]]; then
  echo "site/theme/assets/js/mermaid.min.js is $vendored, frontend locks $locked." >&2
  echo "Copy frontend/node_modules/mermaid/dist/mermaid.min.js and update VENDORED." >&2
  exit 1
fi
