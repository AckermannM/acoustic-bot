#!/bin/sh
# Smoke-tests a built acoustic-bot image: licences and notices of the bundled
# FFmpeg and yt-dlp, and that the Host starts, migrates its database on the
# data volume and answers /api/v1/health.
#
# usage: scripts/image-smoke-test.sh IMAGE
set -eu

image=${1:?usage: $0 IMAGE}
repo=$(cd "$(dirname "$0")/.." && pwd)
failures=0

pass() { printf 'ok    %s\n' "$1"; }
fail() { printf 'FAIL  %s\n' "$1"; failures=$((failures + 1)); }
check() { # check DESCRIPTION COMMAND...
	desc=$1; shift
	if "$@" >/dev/null 2>&1; then pass "$desc"; else fail "$desc"; fi
}
# run PROGRAM ARGS... runs one program in a throwaway container.
run() { ep=$1; shift; docker run --rm --entrypoint "$ep" "$image" "$@"; }

# --- FFmpeg is an LGPL build ------------------------------------------------
buildconf=$(run ffmpeg -hide_banner -buildconf)
case $buildconf in
*--enable-gpl* | *--enable-nonfree*) fail "ffmpeg is built without --enable-gpl/--enable-nonfree" ;;
*) pass "ffmpeg is built without --enable-gpl/--enable-nonfree" ;;
esac
ffmpeg_reports_lgpl() { run ffmpeg -hide_banner -L | grep -q 'GNU Lesser General Public'; }
ffmpeg_encodes_opus() { run ffmpeg -hide_banner -encoders | grep -q libopus; }
check "ffmpeg reports the LGPL" ffmpeg_reports_lgpl
check "ffmpeg can encode Opus" ffmpeg_encodes_opus
check "ffprobe runs" run ffprobe -hide_banner -version
check "yt-dlp runs" run yt-dlp --version

# --- yt-dlp at the pinned version -------------------------------------------
want=$(sed -n 's/^yt-dlp==\([^ ]*\).*/\1/p' "$repo/docker/yt-dlp-requirements.txt")
# The installed distribution's version, as pip pinned it: `yt-dlp --version`
# zero-pads (2026.12.06) where PyPI normalises (2026.12.6).
got=$(run /opt/yt-dlp/bin/python -c 'import importlib.metadata as m; print(m.version("yt-dlp"))')
if [ "$got" = "$want" ]; then pass "yt-dlp is the pinned $want"; else fail "yt-dlp is $got, want the pinned $want"; fi

# --- Notices ----------------------------------------------------------------
ffmpeg_version=$(sed -n 's/^ARG FFMPEG_VERSION=//p' "$repo/Dockerfile")
for f in LICENSE NOTICE ffmpeg/COPYING.LGPLv2.1 ffmpeg/LICENSE.md ffmpeg/SOURCE "ffmpeg/ffmpeg-$ffmpeg_version.tar.xz" yt-dlp/LICENSE yt-dlp/VERSION; do
	check "ships /usr/share/doc/acoustic-bot/$f" run test -s "/usr/share/doc/acoustic-bot/$f"
done

# --- The Host starts on its data volume -------------------------------------
runs_as_non_root() { [ "$(run id -u)" != 0 ]; }
check "runs as a non-root user" runs_as_non_root

volume=acoustic-bot-smoke-$$
container=acoustic-bot-smoke-$$
cleanup() {
	docker rm -f "$container" >/dev/null 2>&1 || true
	docker volume rm "$volume" >/dev/null 2>&1 || true
}
trap cleanup EXIT
docker volume create "$volume" >/dev/null
docker run -d --name "$container" -v "$volume:/data" "$image" >/dev/null

status=starting
for _ in $(seq 60); do
	status=$(docker inspect -f '{{.State.Health.Status}}' "$container")
	[ "$status" = starting ] || break
	sleep 1
done
if [ "$status" = healthy ]; then pass "container becomes healthy"; else
	fail "container becomes healthy (status: $status)"
	docker logs "$container" || true
fi
fetch() { docker exec "$container" wget -qO- "http://127.0.0.1:8080$1"; }
health_is_ok() { fetch /api/v1/health | grep -q '"status":"ok"'; }
web_ui_is_embedded() { fetch / | grep -q '<div id="app">'; }
check "/api/v1/health answers ok" health_is_ok
check "the web UI is embedded" web_ui_is_embedded
check "the database is migrated onto the data volume" docker exec "$container" test -s /data/acoustic-bot.db

if [ "$failures" -gt 0 ]; then
	echo "$failures check(s) failed"
	exit 1
fi
echo "all checks passed"
