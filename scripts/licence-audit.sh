#!/bin/sh
# Fails if any dependency that is compiled or bundled into acoustic-bot is
# under a licence not compatible with AGPL-3.0-or-later (PRD 9): the Go
# modules in the binary and the npm packages in the web UI. It also fails if
# a package bundled into the MIT Stream Deck plugin (stream-deck/) is under
# anything but a permissive licence, so the plugin stays MIT. Build-only
# tools (Vite, esbuild, svelte-check, ...) are not distributed and not
# checked.
#
# Out of scope: the separate programs in the image (FFmpeg, yt-dlp and the
# Alpine packages they run on). They are aggregated, not linked into
# acoustic-bot; scripts/image-smoke-test.sh checks that FFmpeg is an LGPL
# build and that their notices ship.
#
# Needs Go, Node and pnpm on PATH, and `pnpm install` run in web/ and
# stream-deck/.
set -eu
cd "$(dirname "$0")/.."

# SPDX ids, matched exactly. GPL-2.0-only (and bare GPL-2.0, which means the
# same) is deliberately absent: it is incompatible.
allowed="0BSD Apache-2.0 BSD-2-Clause BSD-3-Clause BlueOak-1.0.0 CC0-1.0 ISC MIT
MPL-2.0 Unlicense Zlib
LGPL-2.1 LGPL-2.1-only LGPL-2.1-or-later LGPL-3.0 LGPL-3.0-only LGPL-3.0-or-later
GPL-2.0-or-later GPL-3.0 GPL-3.0-only GPL-3.0-or-later
AGPL-3.0 AGPL-3.0-only AGPL-3.0-or-later"

# Allowed in the Stream Deck plugin: permissive licences only. Its bundle is
# one MIT-licensed file, so no copyleft licence (MPL, LGPL, GPL) may go in.
plugin_allowed="0BSD Apache-2.0 BSD-2-Clause BSD-3-Clause BlueOak-1.0.0 CC0-1.0 ISC MIT
Unlicense Zlib"

# Allowed for fonts only (scripts/npm-licences.mjs): a font ships alongside
# the program as a separate work. The image ships the OFL text with it.
fonts_allowed="OFL-1.1"

echo "== Go modules"
go run github.com/google/go-licenses/v2@v2.0.1 check ./... \
	--ignore github.com/AckermannM/acoustic-bot \
	--allowed_licenses="$(echo $allowed | tr ' ' ',')"

echo "== npm packages in the web UI"
# shellcheck disable=SC2086 # split the list into arguments
(cd web && pnpm licenses list --prod --json) |
	node scripts/npm-licences.mjs $allowed $(printf 'font:%s ' $fonts_allowed)

echo "== npm packages in the Stream Deck plugin"
# shellcheck disable=SC2086 # split the list into arguments
(cd stream-deck && pnpm licenses list --prod --json) |
	node scripts/npm-licences.mjs $plugin_allowed
