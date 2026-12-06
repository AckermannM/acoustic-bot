# Panda as a fork base (ticket #3)

> Research findings for [#3](https://github.com/AckermannM/acoustic-bot/issues/3). Written 2026-12-06.
> Source: KaanBahaSever/panda at commit `6ca35c3` (tag v1.7.2, 2026-12-06), inspected as a clone.
> Its code was **not run**. Repo metadata came from the GitHub API through `gh`. Claims marked
> **(unverified)** were not checked against a primary source.

## Answer

**Don't fork Panda.** Treat it as a reference implementation, and treat its **patched TSLib**
(`lib/TSLib` + `lib/tslib-ts6.patch`) as the one part worth taking if we choose C#.

Panda covers much of the wishlist on paper: multiple bots, a web panel, roles, a REST API and
yt-dlp. It misses on the two things that matter most to us:

1. **No managed local library.** Panda's "Song Library" is a size-capped **cache of YouTube
   downloads keyed by video id**, with least-played eviction. Our #1 feature, importing a
   SinusBot library of local files with folders, playlists and metadata, would need a new
   domain model. It would not be an extension of the existing one.
2. **The engineering bar is far below our goal 5.** There are no unit tests and no CI build or
   tests. Releases are built on the author's machine. Docker dependencies are unpinned. The
   central classes run to 1,000-1,600 lines each.

It is also a single-developer project that is 2 months old and changes very fast. Forking it
also means accepting **OSL-3.0 for the whole derivative**, and its External Deployment clause
covers network use.

## Findings

### Architecture and module boundaries

- One web project (`src/Panda/Panda.csproj`, `Microsoft.NET.Sdk.Web`, `net10.0`) holds 37 C#
  files in a single flat `Panda` namespace. The only other project is the vendored
  `lib/TSLib/TSLib.csproj` (`netstandard2.1`, C# 8). No layering or separate domain project.
  [src/Panda/Panda.csproj, file tree]
- Largest files (line counts via `wc -l`): `TsBot.cs` 1653 (TS connection, every chat command,
  AFK, follow mode, avatar; `partial` spread across files), `Player.cs` 1234, `PanelApi.cs` 1180
  (68 `Map*` route registrations in one static class), `YouTube.cs` 878, `Config.cs` 764
  (settings, users, roles, password hashing, safe file writes), `wwwroot/app.js` 2674.
  The C# backend is about 11k lines; the whole `src`+`tests` tree is about 17k lines.
- Dependencies are wired by constructor injection with ASP.NET Core DI, and `TsBot` and
  `Scheduler` are `BackgroundService`s. `TsBot` takes about 10 concrete collaborators
  (`Player`, `Library`, `Sources`, `RadioBrowser`, `Playlists`, …) and has no interfaces, so
  the seams are concrete classes. [src/Panda/TsBot.cs:40-100]
- Persistence is **JSON files** (`config.json`, the library `IndexFile`, playlists, a JSONL
  history, per-bot `identity.json` and session) written through a `SafeFile` helper. There is
  no database and no migrations. [Config.cs, Library.cs:503-544, Playlists.cs, History.cs, Bots.cs:64-80]
- The panel is vanilla HTML/CSS/JS with no build step, embedded into the binary as resources.
  It is CSP-strict, with no inline scripts or styles. [Panda.csproj, CONTRIBUTING.md]
- The `Track` record is YouTube-centric. `Id` is the YouTube video id, and `Source == null`
  means YouTube. Other sources (`Link` via yt-dlp, `Direct` via ffmpeg, `Radio`) are optional
  extras. [src/Panda/YouTube.cs:10-25]

### Wishlist coverage

| Wishlist item | In Panda? | Notes / source |
|---|---|---|
| Multiple Instances | **Yes** | `BotManager`/`BotInstance` run several in-process bots with a shared song cache, capped by `panel.maxBots` (default 10). `!create bot` spawns more. [Bots.cs, Config.cs:608, docs/GUIDE.md §Multi-Bot] |
| Web panel | **Yes** | Queue, playlists, stats, logs, settings, PWA, 5 languages. [README, wwwroot/] |
| Roles/permissions | **Partly** | Panel roles are hardcoded as `admin`, `dj` and `owner` (owner only for creators of `!create bot`). Chat permissions map TS UIDs/server groups to Admin/DJ/Allowed/Blocked. There are no custom roles or per-permission grants. [Config.cs:425-440, ChatPermissions.cs, GUIDE §Chat Permissions] |
| REST API | **Yes** | Bearer `pk_…` API keys plus SSE for live state, covering bots, state, play, control, sound and radio. Only a small subset is documented, and there is no OpenAPI spec. [ApiKeyAuth.cs, GUIDE §REST & SSE API] |
| yt-dlp | **Yes** | Called as an external process. The installer sets up automatic yt-dlp updates. The Dockerfile pulls `releases/latest` at build time. Deno is a runtime dependency. [Dockerfile, README, YouTube.cs] |
| Local library / file upload | **No** | No upload endpoint or local-file catalogue. "Library" is the YouTube cache. [Library.cs:1-30, GUIDE §Song Library; grep for upload/IFormFile finds only the avatar upload] |
| SinusBot import | **No** | Nothing found. |
| Internet radio | Yes | Radio Browser search plus radio.net title lookup. [Radio.cs, RadioNames.cs] |
| Behind a reverse proxy (Traefik) | Probably | `UseForwardedHeaders` with configurable known proxies, plus a Cloudflare mode. Not tried with Traefik **(unverified)**. [Program.cs:209-220] |
| TS3 | **Claimed, untested** | The README badge says "TeamSpeak 6 & 3". TSLib was originally a TS3 library, but Panda's E2E tests only run against a TS6 server, and its code never mentions TS3. Whether it works on our TS3 server is **unverified**. [README, tests/README.md] |

### Code quality and tests

- **There are no unit tests.** `tests/` holds end-to-end suites only: 31 chat-scenario scripts
  run by a C# driver against a **real local TeamSpeak 6 server** and a fake yt-dlp, plus bash
  suites for API, HTTPS, resilience, self-update and upgrade, and an i18n key check in Node.
  They need WSL/Linux with systemd and a TS6 server you download yourself.
  [tests/README.md, tests/run.sh]
- **CI runs no build and no tests.** The only workflows are `pages.yml` (website) and
  `release.yml`, which runs **only by hand**. Its header says "Releases are built locally
  (scripts/build-release.sh) and uploaded with gh". [.github/workflows/*, commit 7f9b557]
- The code is readable, with consistent and well-commented docstrings. Commit messages show
  a "stage N / stage N review fixes" rhythm. The project is openly AI-assisted (README
  credits Claude; commit f7d6cfa). The first commit (41b74a7) added 32k lines across 148
  files in one go. Correctness rests on the E2E suite, which only the author runs.

### Build reproducibility

- No `packages.lock.json`, no `global.json` (SDK floats within 10.0.x), no `Directory.Packages.props`.
- Dockerfile: base images are tagged `sdk:10.0`/`aspnet:10.0` rather than pinned by digest.
  **yt-dlp and Deno are fetched from `releases/latest` without checksum checks**, so two builds
  of the same commit can differ.
- Releases are self-contained single-file binaries for linux-x64/arm64, win-x64 and osx-arm64,
  with a `SHA256SUMS`. They are built on the author's Windows+WSL machine, so there is no
  provenance trail. [scripts/build-release.sh, `gh release view v1.7.2`]
- TSLib dependencies are dated: NLog 4.7.3, Portable.BouncyCastle 1.8.6.7 and
  System.IO.Pipelines 4.7.2. [lib/TSLib/TSLib.csproj] Panda itself only adds Concentus 2.2.2 (pure-C# Opus).
- Panda includes a self-updater that downloads and swaps its own binary (`SelfUpdate.cs`,
  `Updates.cs`). In a container deployment we would disable or remove it.

### Bus factor and release cadence

- Commits: 83 of 89 are by Kaan Baha Sever, 5 by Spagles (one PR, #8) and 1 by Florian Kierski
  (one PR, #7). **The bus factor is 1.** [`git shortlog -sne`]
- Created 2026-10-07. **35 tags in 2 months** (v0.1.0 → v1.7.2), up to 7 releases in one day
  (2026-10-18). 13 stars, 4 forks, 0 open issues, 9 issues/PRs in total. [`gh release list`, GitHub API]
- Activity is bursty. Most commits fall on 2026-10-12 (19) and 2026-10-18 (17), with quiet
  gaps (2026-11-09 → 11-27). Note that PROJECT-BRIEF.md says "v1.7.1 on 2026-12-05", but
  v1.7.2 shipped on 2026-12-06.
- A fork would have to track a moving upstream with no stable API, or diverge right away.

### TSLib (the protocol layer)

- Vendored from Splamy/TS3AudioBot at `a69a38d` (2025-04-10, a typo-fix merge). Before that,
  upstream's last substantive commit was 2021-04-09. **Upstream TSLib is effectively
  unmaintained**, so Panda's TS6 patch is the most current maintenance of it that we found.
  [lib/README.md, GitHub API commits on Splamy/TS3AudioBot]
- The patch is small and documented. It handles the TS5/6 license block type 8 in the
  handshake, makes `Connect` fail properly when the server rejects the connection, and fixes
  an `initserver` nickname mixup. It also switches the target to `netstandard2.1`.
  [lib/README.md, lib/tslib-ts6.patch]
- This is the reusable asset. Taking only `lib/TSLib` and the patch is a much smaller
  commitment than forking Panda.

### Licence (OSL-3.0)

- §1(c): derivative works we distribute must be licensed under OSL-3.0. [LICENSE]
- §5 External Deployment: making the work "available as an application intended for use over a
  network" by anyone other than us counts as distribution. Our community using the web panel
  and bot would very likely trigger it, so we would have to publish the source of our
  modifications under OSL-3.0. [LICENSE §5]
- §3: the source must be offered alongside it. A public repo satisfies this. [LICENSE §3]
- Forking Panda therefore **fixes our licence as OSL-3.0**. TSLib is OSL-3.0 too
  (`lib/TSLib/LICENSE-OSL-3.0`). If we use TSLib as a separate library, how far the copyleft
  reaches into our own code depends on whether our code counts as a "Derivative Work". That is
  a legal question and **unverified**. OSL-3.0 is widely described as GPL-incompatible
  **(unverified here, not checked against FSF/OSI primary text)**.

### What we would inherit vs rip out (if we forked anyway)

**Keep:** patched TSLib, the TS connection/reconnect/identity-level handling (`TsBot`,
`IdentityLevel.cs`), the audio pipeline (Opus via Concentus, leveler/limiter, EQ), the
yt-dlp/radio sources, the panel security pieces (CSRF, session revocation, API keys), and the
E2E chat-scenario idea.

**Rip out or rework:** the YouTube-id-centric `Track` and `Library` (replace them with a real
local catalogue for the SinusBot import), the JSON-file persistence (if we want a DB), the
self-updater, the Windows/macOS release path and AI-agent installer, the hardcoded role model,
and the God-classes (`TsBot`, `Player`, `PanelApi`, `Config`), which need splitting before
they can be unit-tested. That is most of the domain core, which is why we recommend against a
fork.

## Not verified

- Whether Panda or TSLib connects and plays on **our TS3 server**. This belongs in the M2 spike.
- Panda's real memory use (~130 MB, as the README claims).
- Behaviour behind Traefik.
- OSL-3.0 reach and compatibility questions (legal).
