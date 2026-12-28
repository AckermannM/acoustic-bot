# acoustic-bot

A self-hosted music bot for TeamSpeak 3 and [Fluxer](https://fluxer.com), managed through a web UI. Licensed [AGPL-3.0-or-later](LICENSE).

acoustic-bot is self-hosted and non-commercial. Some of its features sit against third-party terms (YouTube, Spotify, Deezer). **Complying with those terms is the operator's responsibility.** See [ADR-0002](docs/adr/0002-third-party-terms-stance.md).

- Deploying: [docs/deployment.md](docs/deployment.md)
- Setting up an Instance on Fluxer: [docs/fluxer.md](docs/fluxer.md)
- What changed: [CHANGELOG.md](CHANGELOG.md)
- What v1 will do: [docs/prd/v1.md](docs/prd/v1.md)
- Decisions: [docs/adr/](docs/adr/)
- Terms: [GLOSSARY.md](GLOSSARY.md)
- The Stream Deck plugin (MIT): [stream-deck/](stream-deck/README.md)

## Development

You need Go (see `go.mod`), Node (see `web/.nvmrc`), pnpm and [golangci-lint](https://golangci-lint.run/welcome/install/) at the version CI pins (`.github/workflows/ci.yml`). The pnpm version is pinned in `web/package.json`; `corepack enable` installs exactly that one (without it, `scripts/dev.sh` runs it through corepack).

Install the Git hooks once per clone. Before each commit they lint and type-check what changed (Go, web UI and Stream Deck plugin), and before each push they run the Go tests:

```sh
go tool lefthook install
```

```sh
scripts/dev.sh                     # Host on :8080 (data in ./data) + web UI with hot reload on :5173
go test ./...                      # Go tests; no Node needed
go test -tags sandbox ./internal/sinusbot/  # local only: against the gitignored SinusBot snapshot in .sandbox/
scripts/lint-go.sh                 # golangci-lint at CI's version
(cd web && pnpm run lint)          # ESLint the web UI
(cd web && pnpm run check)         # type-check the web UI
(cd web && pnpm run build)         # build the web UI into web/dist/ui, embedded by `go build`
(cd stream-deck && pnpm run check) # type-check and test the Stream Deck plugin (lint and build likewise)
node scripts/release.mjs check-pins # the Compose files pin one release, which has its CHANGELOG.md section
scripts/licence-audit.sh           # the CI licence audit (run `pnpm install` in web/ and stream-deck/ first)
scripts/image-smoke-test.sh IMAGE  # checks a built image
```

The web UI reloads by itself; Go changes need a restart of the Host. Inside [herdr](https://herdr.dev), `scripts/dev.sh` opens an "acoustic-bot dev" tab with one shell pane for the Host and one for the web UI, so restarting the Host is Ctrl+C, Up, Enter in its pane. Elsewhere (or with `--no-herdr`) it runs both in the current terminal, and Ctrl+C stops both. `scripts/dev.sh backend` and `scripts/dev.sh frontend` run one half each.

## Releases

acoustic-bot is in beta. Each [release](https://github.com/AckermannM/acoustic-bot/releases) has one version, such as `0.1.0-beta.1`, for the Host, the Egress and the Stream Deck plugin; [CHANGELOG.md](CHANGELOG.md) says what changed. Run the same version on the Host and its Egresses.

- The images `ghcr.io/ackermannm/acoustic-bot` and `ghcr.io/ackermannm/acoustic-bot-egress` are tagged with the exact version (what the Compose examples pin), `beta` for the newest beta, `latest` (until 1.0 the newest release) and `main` for unreleased builds.
- Each release attaches the Stream Deck plugin, the standalone Egress binaries for linux/amd64 and linux/arm64, and `SHA256SUMS`.
- Upgrading: back up the data volume, change the tag, pull and restart; migrations run on start. Rolling back: restore that backup, since an older Host refuses a newer database. Details: [docs/deployment.md](docs/deployment.md#upgrading-and-rolling-back).
- From this beta on, a Host keeps its data through every later release. `/api/v1` and the Companion App contract may change before 1.0; the release notes call out every change.

## Publishing

`main` only changes through pull requests, and CI runs on those. Pushing a version tag such as `v0.1.0-beta.1` releases: the **Image and release** workflow checks the tag, publishes both images and creates the GitHub Release. The checklist is [docs/releasing.md](docs/releasing.md). Between releases, running that workflow by hand on `main` (`gh workflow run image.yml --ref main`) publishes both images tagged `main` and `sha-<commit>`.
