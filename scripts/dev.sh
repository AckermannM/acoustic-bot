#!/bin/sh
# Dev server: the Host on :8080 with its data in ./data, and the web UI with
# hot reload on http://localhost:5173, which proxies /api to the Host.
#
# usage: scripts/dev.sh [--no-herdr]   both, see below
#        scripts/dev.sh backend        only the Host
#        scripts/dev.sh frontend       only the web UI
#
# Inside herdr (https://herdr.dev), it opens an "acoustic-bot dev" tab with a
# shell for each and returns: restart one with Ctrl+C, Up, Enter in its pane.
# Elsewhere, or with --no-herdr, it runs both here and Ctrl+C stops both.
#
# Set ACOUSTIC_BOT_* variables to override the defaults (see
# docs/deployment.md); ACOUSTIC_BOT_LISTEN must stay on :8080 for the proxy.
set -eu
cd "$(dirname "$0")/.."

export ACOUSTIC_BOT_DATA_DIR="${ACOUSTIC_BOT_DATA_DIR:-./data}"
export ACOUSTIC_BOT_LISTEN="${ACOUSTIC_BOT_LISTEN:-127.0.0.1:8080}"

# pnpm, or corepack running the version pinned in web/package.json.
pnpm=pnpm
command -v pnpm >/dev/null || pnpm="corepack pnpm"

backend() {
	exec go run ./cmd/acoustic-bot
}

frontend() {
	cd web
	$pnpm install --frozen-lockfile --reporter=silent
	exec $pnpm run dev
}

# Both in this terminal. The Host runs as a built binary rather than under
# `go run`, so stopping it reaches the Host itself and it shuts down cleanly.
here() {
	(cd web && $pnpm install --frozen-lockfile --reporter=silent)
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
	cd web && $pnpm run dev
}

# Both in a new herdr tab, one shell pane each.
in_herdr() {
	# The panes start fresh shells: hand them this shell's overrides.
	set --
	for name in $(env | sed -n 's/^\(ACOUSTIC_BOT_[A-Z_]*\)=.*/\1/p'); do
		set -- "$@" --env "$name=$(printenv "$name")"
	done

	tab=$(herdr tab create --workspace "$HERDR_WORKSPACE_ID" --cwd "$PWD" \
		--label "acoustic-bot dev" --focus "$@")
	host_pane=$(printf '%s' "$tab" | jq -er .result.root_pane.pane_id)
	ui_pane=$(herdr pane split --pane "$host_pane" --direction right --cwd "$PWD" \
		--no-focus "$@" | jq -er .result.pane.pane_id)

	herdr pane run "$host_pane" scripts/dev.sh backend >/dev/null
	herdr pane run "$ui_pane" scripts/dev.sh frontend >/dev/null
	echo "dev: started in the herdr tab \"acoustic-bot dev\" (Host: $host_pane, web UI: $ui_pane)"
}

case "${1:-}" in
backend) backend ;;
frontend) frontend ;;
--no-herdr) here ;;
"")
	if [ "${HERDR_ENV:-}" = 1 ] && command -v herdr >/dev/null && command -v jq >/dev/null; then
		in_herdr
	else
		here
	fi
	;;
*)
	sed -n 's/^# usage: /usage: /p; s/^#        scripts/       scripts/p' "$0" >&2
	exit 2
	;;
esac
