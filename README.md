# acoustic-bot

A self-hosted music bot for TeamSpeak, managed through a web UI. Licensed [AGPL-3.0-or-later](LICENSE).

acoustic-bot is self-hosted and non-commercial. Some of its features sit against third-party terms (YouTube, Spotify, Deezer). **Complying with those terms is the operator's responsibility.** See [ADR-0002](docs/adr/0002-third-party-terms-stance.md).

- Deploying: [docs/deployment.md](docs/deployment.md)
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
scripts/licence-audit.sh           # the CI licence audit (run `pnpm install` in web/ and stream-deck/ first)
scripts/image-smoke-test.sh IMAGE  # checks a built image
```

The web UI reloads by itself; Go changes need a restart of the Host. Inside [herdr](https://herdr.dev), `scripts/dev.sh` opens an "acoustic-bot dev" tab with one shell pane for the Host and one for the web UI, so restarting the Host is Ctrl+C, Up, Enter in its pane. Elsewhere (or with `--no-herdr`) it runs both in the current terminal, and Ctrl+C stops both. `scripts/dev.sh backend` and `scripts/dev.sh frontend` run one half each.

## Publishing the image

`main` only changes through pull requests, and CI runs on those. Publishing the image to GHCR is a separate, manual step: run the **Image** workflow on `main` ("Run workflow" in GitHub Actions, or `gh workflow run image.yml --ref main -f tag=v0.1.0`). It tags `main`, `sha-<commit>` and the optional `tag`.
