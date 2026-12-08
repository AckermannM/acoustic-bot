#!/usr/bin/env bash
# Runs golangci-lint at the version CI pins, so local results match CI's.
set -euo pipefail
cd "$(dirname "$0")/.."

want=$(sed -n 's/^ *version: v\([0-9.]*\)$/\1/p' .github/workflows/ci.yml | head -n1)
if ! command -v golangci-lint >/dev/null; then
  echo "golangci-lint isn't installed; CI uses v$want: https://golangci-lint.run/welcome/install/" >&2
  exit 1
fi
have=$(golangci-lint version --short)
if [[ "$have" != "$want" ]]; then
  echo "golangci-lint is $have, but CI uses $want; install that version so results match." >&2
  exit 1
fi
exec golangci-lint run ./...
