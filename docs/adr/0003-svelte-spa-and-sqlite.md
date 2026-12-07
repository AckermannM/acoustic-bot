# Web UI in Svelte, state in SQLite on the data volume

The web UI is a **Svelte 5 single-page app built with Vite and TypeScript**. It is compiled to static files, embedded in the Go binary, and served next to `/api/v1`, which is the only thing it talks to. Dark and light mode are plain CSS custom properties: by default they follow the browser's `prefers-color-scheme`, and a stored manual choice overrides it. State lives in **one SQLite database** on the data volume (`/data/acoustic-bot.db`), opened with the pure-Go `modernc.org/sqlite` driver. Migrations are numbered SQL files embedded in the binary and run on startup, and SQLite's `user_version` records the schema version. The opaque blob store of [ADR-0002](0002-third-party-terms-stance.md) will be a directory on the same volume, holding files named by their SHA-256. SQLite holds the metadata, so it doesn't store the audio itself.

Decided in "Walking skeleton: build, CI, image, Compose, web shell" (#24), within the constraints of the [v1 PRD §9](../prd/v1.md#9-implementation-decisions-with-constraints).

## Considered Options

Frontend:
- **React (+ Vite):** the biggest ecosystem, but more runtime and more boilerplate for live state. The WebSocket-driven now-playing and Queue views are simpler with Svelte's runes.
- **SvelteKit:** its routing and SSR are made for a Node server. With the static adapter it becomes a heavier SPA than plain Svelte, and we have no use for its server side.
- **Server-rendered HTML with htmx:** no build step, but the UI would need HTML endpoints next to `/api/v1`, which breaks "the web UI talks only to `/api/v1`".

Database:
- **PostgreSQL:** a second container to run and back up, for one Host with a handful of Users.
- **SQLite via `mattn/go-sqlite3`:** faster, but cgo. That breaks the static `CGO_ENABLED=0` build of [ADR-0001](0001-go-fresh-codebase-agpl.md) and cross-compilation for arm64.
- **Blobs inside SQLite:** one file to back up, but the database would grow to the Library's size, and every Track read would go through SQL.

## Consequences

- Backups are the data volume. Copy the database with `sqlite3 .backup` (or with the Host stopped), because WAL mode keeps recent writes in `acoustic-bot.db-wal`.
- Only one acoustic-bot process may use a data volume at a time.
- The migration runner refuses a database whose `user_version` is newer than the running release knows, so rolling back to an older image fails at startup instead of corrupting data. Downgrades need a backup restore.
- The image build needs Node only in a build stage; the runtime image has no Node.
- `go build` works without Node. The binary then serves a "web UI not built" page instead of the UI, which keeps `go test ./...` independent of the frontend toolchain.
