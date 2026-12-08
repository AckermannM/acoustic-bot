#!/bin/sh
# Smoke-tests a built acoustic-bot-egress image: it runs as non-root,
# ships its licence, refuses to start without a Host address or with a
# plain-http one, and asks for a pairing token when it has no credential.
#
# usage: scripts/egress-image-smoke-test.sh IMAGE
set -eu

image=${1:?usage: $0 IMAGE}
failures=0

pass() { printf 'ok    %s\n' "$1"; }
fail() { printf 'FAIL  %s\n' "$1"; failures=$((failures + 1)); }
check() { # check DESCRIPTION COMMAND...
	desc=$1; shift
	if "$@" >/dev/null 2>&1; then pass "$desc"; else fail "$desc"; fi
}

prints_version() { docker run --rm "$image" version | grep -q .; }
check "prints its version" prints_version

# Distroless has no shell or id: read the user from the image config.
runs_as_non_root() {
	user=$(docker image inspect -f '{{.Config.User}}' "$image")
	[ -n "$user" ] && [ "$user" != 0 ] && [ "$user" != root ]
}
check "runs as a non-root user" runs_as_non_root

refuses() { ! docker run --rm "$@" "$image" >/dev/null 2>&1; }
check "refuses to start without ACOUSTIC_URL" refuses
check "refuses a plain-http ACOUSTIC_URL" refuses -e ACOUSTIC_URL=http://music.example.org

# Unpaired and without a token it stops and says so, after checking the
# data volume, which must be writable by its user.
volume=acoustic-bot-egress-smoke-$$
cleanup() { docker volume rm "$volume" >/dev/null 2>&1 || true; }
trap cleanup EXIT
docker volume create "$volume" >/dev/null
asks_for_a_token() {
	out=$(docker run --rm -v "$volume:/data" -e ACOUSTIC_URL=https://music.example.org "$image" 2>&1 || true)
	echo "$out" | grep -q ACOUSTIC_PAIRING_TOKEN
}
check "asks for a pairing token when not paired" asks_for_a_token

# ships FILE TEXT: the image has /usr/share/doc/acoustic-bot-egress/FILE
# containing TEXT. Distroless has no shell, so copy it out.
ships() {
	docker create --name "$volume-doc" "$image" >/dev/null
	docker cp "$volume-doc:/usr/share/doc/acoustic-bot-egress/$1" - | tar -xO | grep -q "$2"
	status=$?
	docker rm "$volume-doc" >/dev/null
	return $status
}
check "ships the AGPL licence" ships LICENSE 'GNU AFFERO GENERAL PUBLIC LICENSE'
check "ships the third-party notices" ships NOTICE 'yamux'

if [ "$failures" -gt 0 ]; then
	echo "$failures check(s) failed"
	exit 1
fi
echo "all checks passed"
