#!/bin/sh
# Fails if any dependency that ships in acoustic-bot is under a licence not
# compatible with AGPL-3.0-or-later (PRD 9). Covers the Go modules compiled
# into the binary and the npm packages bundled into the web UI. Build-only
# tools (Vite, svelte-check, ...) are not distributed and not checked.
#
# Needs Go and Node on PATH; downloads pinned versions of the checkers.
set -eu
cd "$(dirname "$0")/.."

# SPDX ids. GPL-2.0-only is deliberately absent: it is incompatible.
allowed="0BSD Apache-2.0 BSD-2-Clause BSD-3-Clause BlueOak-1.0.0 CC0-1.0 ISC MIT MPL-2.0 Unlicense Zlib LGPL-2.1 LGPL-3.0 GPL-3.0 AGPL-3.0"

echo "== Go modules"
go run github.com/google/go-licenses/v2@v2.0.1 check ./... \
	--ignore github.com/AckermannM/acoustic-bot \
	--allowed_licenses="$(echo "$allowed" | tr ' ' ',')"

echo "== npm packages in the web UI"
(cd web && npx --yes license-checker-rseidelsohn@5.0.1 \
	--production --excludePrivatePackages --summary \
	--onlyAllow "$(echo "$allowed" | tr ' ' ';')")
