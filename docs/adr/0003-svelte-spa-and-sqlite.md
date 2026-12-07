# Web UI in Svelte, state in SQLite on the data volume

The web UI is a **Svelte 5 single-page app built with Vite and TypeScript**, styled with **Tailwind CSS v4** and built from **shadcn-svelte** components (preset Vega, on bits-ui, with Lucide icons). It is compiled to static files, embedded in the Go binary, and served next to `/api/v1`, which is the only thing it talks to. shadcn-svelte copies each component's source into `web/src/lib/components/ui`, so we own and edit that code rather than depending on a component library's releases; its CLI (`components.json`) adds more. Dark and light mode come from mode-watcher: the `.dark` class switches shadcn's theme variables, the default follows the browser's `prefers-color-scheme`, and a stored choice overrides it. A small inline script in `index.html` applies the stored choice before first paint, which mode-watcher alone can't do outside SvelteKit. State lives in **one SQLite database** on the data volume (`/data/acoustic-bot.db`), opened with the pure-Go `modernc.org/sqlite` driver. Migrations are numbered SQL files embedded in the binary and run on startup, and SQLite's `user_version` records the schema version. The opaque blob store of [ADR-0002](0002-third-party-terms-stance.md) will be a directory on the same volume, holding files named by their SHA-256. SQLite holds the metadata, so it doesn't store the audio itself.

Decided in "Walking skeleton: build, CI, image, Compose, web shell" (#24), within the constraints of the [v1 PRD §9](../prd/v1.md#9-implementation-decisions-with-constraints).

## Considered Options

Frontend:
- **React (+ Vite):** the biggest ecosystem, but more runtime and more boilerplate for live state. The WebSocket-driven now-playing and Queue views are simpler with Svelte's runes.
- **SvelteKit:** its routing and SSR are made for a Node server. With the static adapter it becomes a heavier SPA than plain Svelte, and we have no use for its server side.
- **Hand-written CSS and components:** we started that way, but a Library manager needs tables, dialogs, menus and forms with proper keyboard and screen-reader behaviour. Writing those well is a project of its own. shadcn-svelte gives accessible ones (via bits-ui) whose source we still own.
- **A packaged component library (Skeleton, Flowbite-Svelte):** less code in the repo, but restyling and fixing go through someone else's release cycle.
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
- Everything that ends up in the built UI (its code, CSS or fonts) is a runtime dependency in `web/package.json`, even though only Vite reads it, so the licence audit, which checks production dependencies, covers it. The Inter font is OFL-1.1, which the audit allows for font packages only. Its licence text ships in the image.
- `go build` works without Node. The binary then serves a "web UI not built" page instead of the UI, which keeps `go test ./...` independent of the frontend toolchain.
