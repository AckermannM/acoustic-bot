#!/bin/sh
# One-command dev server: the Host on :8080 with its data in ./data, and the
# web UI with hot reload on http://localhost:5173, which proxies /api to the
# Host. Ctrl+C stops both. Go changes need a restart of this script.
#
# Set ACOUSTIC_BOT_* variables to override the defaults (see
# docs/deployment.md); ACOUSTIC_BOT_LISTEN must stay on :8080 for the proxy.
set -eu
cd "$(dirname "$0")/.."

export ACOUSTIC_BOT_DATA_DIR="${ACOUSTIC_BOT_DATA_DIR:-./data}"
export ACOUSTIC_BOT_LISTEN="${ACOUSTIC_BOT_LISTEN:-127.0.0.1:8080}"

(cd web && pnpm install --frozen-lockfile --reporter=silent)

# Run the built binary rather than `go run`, so Ctrl+C reaches the Host
# itself and it shuts down cleanly instead of being orphaned.
bin=$(mktemp -d)
go build -o "$bin/acoustic-bot" ./cmd/acoustic-bot
"$bin/acoustic-bot" &
host=$!
trap 'kill "$host" 2>/dev/null; wait "$host" 2>/dev/null; rm -rf "$bin"' EXIT
trap 'exit 130' INT TERM

until "$bin/acoustic-bot" healthcheck 2>/dev/null; do
	kill -0 "$host" 2>/dev/null || { echo "dev: the Host failed to start" >&2; exit 1; }
	sleep 0.2
done

cd web && pnpm run dev
