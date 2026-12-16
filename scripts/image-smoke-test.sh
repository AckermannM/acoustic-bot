#!/bin/sh
# Smoke-tests a built acoustic-bot image: licences and notices of the bundled
# FFmpeg and yt-dlp, that yt-dlp has its challenge solver and Deno, and that the Host starts, migrates its database on the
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

# --- yt-dlp at the pinned version -------------------------------------------
# yt-dlp zero-pads its version (2026.12.06) where the pin is normalised
# (2026.12.6); compare them with leading zeros stripped.
normalise() { awk -F. -v OFS=. '{ for (i = 1; i <= NF; i++) $i += 0; print }'; }
want=$(sed -n 's/^yt-dlp==\([^ ]*\).*/\1/p' "$repo/docker/yt-dlp-requirements.txt" | normalise)
got=$(run yt-dlp --version | normalise)
if [ "$got" = "$want" ]; then pass "yt-dlp is the pinned $want"; else fail "yt-dlp is $got, want the pinned $want"; fi

# --- yt-dlp can solve YouTube's JS challenges -------------------------------
# The solver scripts are pinned at exactly the version yt-dlp pins in its
# "default" extra, and Deno runs them as the image's user.
pinned_ejs=$(sed -n 's/^yt-dlp-ejs==\([^ ]*\).*/\1/p' "$repo/docker/yt-dlp-requirements.txt")
required_ejs=$(run /opt/yt-dlp/bin/python -c 'import importlib.metadata as m; print("\n".join(m.requires("yt-dlp") or []))' |
	sed -n "s/^yt-dlp-ejs==\([^ ;]*\) *; *extra == ['\"]default['\"].*/\1/p")
installed_ejs=$(run /opt/yt-dlp/bin/python -c 'import importlib.metadata as m; print(m.version("yt-dlp-ejs"))')
if [ -n "$pinned_ejs" ] && [ "$pinned_ejs" = "$required_ejs" ]; then
	pass "the pinned yt-dlp-ejs $pinned_ejs is the one yt-dlp requires"
else
	fail "the pinned yt-dlp-ejs is '$pinned_ejs', yt-dlp requires '$required_ejs'"
fi
if [ "$installed_ejs" = "$pinned_ejs" ]; then pass "yt-dlp-ejs $pinned_ejs is installed"; else fail "yt-dlp-ejs is '$installed_ejs', want the pinned $pinned_ejs"; fi
deno_runs_as_acoustic() { [ "$(run id -un)" = acoustic ] && run deno --version; }
check "deno runs as the acoustic user" deno_runs_as_acoustic
# yt-dlp -v prints what it found before it complains of the missing URL.
ytdlp_debug=$(run yt-dlp -v 2>&1 || true)
ytdlp_finds() { printf '%s\n' "$ytdlp_debug" | grep "\[debug\] $1" | grep -q "$2"; }
check "yt-dlp finds yt_dlp_ejs" ytdlp_finds 'Optional libraries:' "yt_dlp_ejs-$pinned_ejs"
check "yt-dlp finds deno" ytdlp_finds 'JS runtimes:' 'deno-'

# --- Notices ----------------------------------------------------------------
ffmpeg_version=$(sed -n 's/^ARG FFMPEG_VERSION=//p' "$repo/Dockerfile")
for f in LICENSE NOTICE ffmpeg/COPYING.LGPLv2.1 ffmpeg/LICENSE.md ffmpeg/SOURCE "ffmpeg/ffmpeg-$ffmpeg_version.tar.xz" yt-dlp/LICENSE yt-dlp/VERSION yt-dlp-ejs/LICENSE yt-dlp-ejs/VERSION yt-dlp-ejs/BUNDLED-LICENCES.txt fonts/Inter-OFL.txt; do
	check "ships /usr/share/doc/acoustic-bot/$f" run test -s "/usr/share/doc/acoustic-bot/$f"
done

bundles() { run grep -q "Name: $1" /usr/share/doc/acoustic-bot/yt-dlp-ejs/BUNDLED-LICENCES.txt; }
check "the yt-dlp-ejs notices name astring" bundles astring
check "the yt-dlp-ejs notices name meriyah" bundles meriyah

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
