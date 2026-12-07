# acoustic-bot

A self-hosted music bot for TeamSpeak, managed through a web UI. Licensed [AGPL-3.0-or-later](LICENSE).

acoustic-bot is self-hosted and non-commercial. Some of its features sit against third-party terms (YouTube, Spotify, Deezer). **Complying with those terms is the operator's responsibility.** See [ADR-0002](docs/adr/0002-third-party-terms-stance.md).

- Deploying: [docs/deployment.md](docs/deployment.md)
- What v1 will do: [docs/prd/v1.md](docs/prd/v1.md)
- Decisions: [docs/adr/](docs/adr/)
- Terms: [GLOSSARY.md](GLOSSARY.md)

## Development

You need Go (see `go.mod`) and Node (see `web/.nvmrc`).

```sh
go test ./...                       # Go tests; no Node needed
(cd web && npm ci && npm run build) # build the web UI into web/dist/ui
ACOUSTIC_BOT_DATA_DIR=./data go run ./cmd/acoustic-bot  # serve on :8080
(cd web && npm run dev)             # web UI with hot reload, proxying /api to :8080
scripts/licence-audit.sh            # the CI licence audit
scripts/image-smoke-test.sh IMAGE   # checks a built image
```
