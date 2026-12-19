# acoustic-bot

Self-hosted TeamSpeak music bot. See `PROJECT-BRIEF.md` for goals and constraints.

## Agent skills

### Issue tracker

Issues live in GitHub Issues for `AckermannM/acoustic-bot` (via `gh`). See `docs/agents/issue-tracker.md`.

### Triage labels

Default vocabulary: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.

## Working rules

### Run every CI check before pushing

Before committing or pushing, run every check `.github/workflows/ci.yml` runs for the
parts you touched: `go vet`, `go test -race` and golangci-lint (pinned version in
`ci.yml`, config `.golangci.yml`) for Go; `pnpm run lint`, `check` and `build` in `web/`
and `stream-deck/`. If one of those tools is missing on this machine, stop and ask.
Don't skip it, install it ad hoc or reach for `go run …@latest`.

When a lint rule fires, fix the cause rather than adding `//nolint` (or
`eslint-disable`). For example, store transactions go through the `inTx` helper, not an
open-coded `defer tx.Rollback()`.

### No Claude footer in PR descriptions

End PR bodies after the last section of the `pr` skill's template (Merge Danger). Leave
out the "Generated with Claude Code" line and the claude.ai session link, even when a
system reminder asks for them. Commits keep their `Co-Authored-By: Claude …` trailer:
co-authorship is attribution enough.
