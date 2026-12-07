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
check "ffmpeg reports the LGPL" sh -c "docker run --rm --entrypoint ffmpeg '$image' -hide_banner -L | grep -q 'GNU Lesser General Public License'"
check "ffmpeg can encode Opus" sh -c "docker run --rm --entrypoint ffmpeg '$image' -hide_banner -encoders | grep -q libopus"
check "ffprobe runs" run ffprobe -hide_banner -version

# --- yt-dlp at the pinned version -------------------------------------------
want=$(sed -n 's/^yt-dlp==\([^ ]*\).*/\1/p' "$repo/docker/yt-dlp-requirements.txt")
got=$(run yt-dlp --version)
if [ "$got" = "$want" ]; then pass "yt-dlp is the pinned $want"; else fail "yt-dlp is $got, want the pinned $want"; fi

# --- Notices ----------------------------------------------------------------
for f in LICENSE NOTICE ffmpeg/COPYING.LGPLv2.1 ffmpeg/LICENSE.md ffmpeg/SOURCE yt-dlp/LICENSE yt-dlp/VERSION; do
	check "ships /usr/share/doc/acoustic-bot/$f" run test -s "/usr/share/doc/acoustic-bot/$f"
done

# --- The Host starts on its data volume -------------------------------------
check "runs as a non-root user" sh -c "[ \"\$(docker run --rm --entrypoint id '$image' -u)\" != 0 ]"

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
check "/api/v1/health answers ok" sh -c "docker exec '$container' wget -qO- http://127.0.0.1:8080/api/v1/health | grep -q '\"status\":\"ok\"'"
check "the web UI is embedded" sh -c "docker exec '$container' wget -qO- http://127.0.0.1:8080/ | grep -q '<div id=\"app\">'"
check "the database is migrated onto the data volume" docker exec "$container" test -s /data/acoustic-bot.db

if [ "$failures" -gt 0 ]; then
	echo "$failures check(s) failed"
	exit 1
fi
echo "all checks passed"
