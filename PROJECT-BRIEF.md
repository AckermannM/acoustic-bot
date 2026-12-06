# acoustic-bot — Project Brief

> Starting point for a self-hosted TeamSpeak music bot. This brief records the research,
> constraints and open questions gathered before any code was written. It is input for the
> PRD / planning phase, not a design. Anything marked **(unverified)** must be checked before
> it is relied on.
>
> Written 2026-12-06.

---

## 1. Why this project exists

- Our community's TeamSpeak needs a music bot with a web UI.
- **SinusBot**, the previous de-facto standard, is effectively dead (see §3).
- **TS3MusicBot**, the commercial alternative, is closed source and relies on a license server. Our
  admin's first setup failed with `License check failed (java.lang.Exception: Empty string)`.
  Every cause we could check on our side was ruled out: active license, matching
  `CONFIG_NUMBER`, outbound HTTPS from the container, public TS IP on the license, fresh config,
  single bot, free ports. That left us depending on the vendor's support. **Not depending on a
  vendor's license server is a core motivation.**
- We have a **large existing SinusBot library** on the server. Migrating it is the #1 feature.

## 2. Goals and non-goals

### Goals
1. **Library migration from SinusBot.** Import audio files plus their metadata (titles, artists,
   folders, playlists) without loss.
2. Play music in a TeamSpeak channel. Sources: local library, YouTube (via yt-dlp), internet radio,
   and probably other yt-dlp-supported sources.
3. A web UI for library management and playback control, plus chat commands.
4. Runs as a Docker container behind our existing Traefik (`websecure`, cert resolver
   `production`).
5. **Well engineered**: tests, clear module boundaries, reproducible builds, documented
   decisions (ADRs). Not a one-shot vibe-coded bot.

### Non-goals (for now)
- Re-implementing or reviving SinusBot itself. We copy *functionality* we like, never code.
- A commercial product or hosted service.
- Discord support. Possible later, but it must not shape the core design up front.

## 3. Landscape research (as of 2026-12-06)

### SinusBot: what happened
- Closed-source, by Michael Friese ("flyth"). README: *"(C) Copyright 2013-2022 … All rights
  reserved"*, licensed for personal, non-commercial use only.
- 1.0.2 (Mar 2023) removed the licensing system. A **1.1f** Linux build dated 2025-01-28 also
  exists (a local copy is in `~/Downloads/sinusbot-1.1f-amd64`; tarball sha256
  `0debfa6dd9b41c422f776803255d3317a69d143d98a802ee13badb401114dc3b`; **its download source
  is unverified, so run it only sandboxed**).
- sinusbot.com and forum.sinusbot.com return HTTP 500. All repos in the GitHub `SinusBot` org are
  archived (org last changed around 2026-11-23). There was no announcement or public drama; it
  just faded out.
- Community "forks" are only Docker repackagings of the binary (e.g. yt-dlp swaps), because
  there is no source to fork.
- Architecture, from inspecting the package: a large stripped x86-64 binary (very likely Go,
  judging by the credited libraries sqlx, gorilla/websocket and go-sqlite3). It **drives the
  official TS3 client** through `plugin/libsoundbot_plugin.so` (`TS3Path` in config) and bundles
  its own FFmpeg libs. It has no native TS protocol and no native TS6.
- The bundled scripts in `scripts/` are plain JS. `command.js` and `sinusbot-commands.js` are MIT
  (David Kartnaller). The scripting API is publicly documented at sinusbot.github.io.

### Open-source candidates

| Project | Lang / licence | TS support | Connection | Notes |
|---|---|---|---|---|
| [KaanBahaSever/panda](https://github.com/KaanBahaSever/panda) | C# .NET 10, OSL-3.0 | TS6 + TS3 | Native, using **TSLib** (from TS3AudioBot) with a TS6 handshake patch (`lib/tslib-ts6.patch`) | Web panel, roles, REST API, multi-bot, ~130 MB RAM. Created 2026-10, v1.7.1 on 2026-12-05. Mostly one developer. |
| [ulaski/mendil](https://github.com/ulaski/mendil) | Node.js, GPL-3.0 | TS3 + TS6 | "Classic" = official TS3 client headless (x86, ~300 MB); "Native" = `@honeybbq/teamspeak` (experimental) | Chat-driven, no web panel seen. yt-dlp auto-update. Created 2026-11. Mostly one developer. |
| [hessbey/teamspeak-music-bot](https://github.com/hessbey/teamspeak-music-bot) | Rust, MIT | TS6 + TS3 | Native client | Docker on ghcr. Created 2026-11-27, very young. |
| [Ruadhri17/teamspeak-music-bot](https://github.com/Ruadhri17/teamspeak-music-bot) | Rust, Apache-2.0 | TS3 server (TS6 clients ok) | ReSpeak **tsclientlib** | Single binary, chat-driven. Created 2026-11. |
| [ZHANGTIANYAO1/teamspeak-music-bot](https://github.com/ZHANGTIANYAO1/teamspeak-music-bot) | TypeScript, MIT | TS3 + TS6 | Native | 214★, focused on NetEase/QQ Music, docs in Chinese. |
| [Bettehem/ts3-musicbot](https://github.com/Bettehem/ts3-musicbot) | Kotlin, GPL-3.0 | TS3 | Drives real TS client + Spotify/ncspot | Mature but heavy. |
| [Splamy/TS3AudioBot](https://github.com/Splamy/TS3AudioBot) | C#, OSL-3.0 | TS3 | TSLib | Last release 0.12.0 (2021), effectively dormant. Its TSLib lives on in Panda. |

Avoid `smallkids868/ts3-music-bot`: no licence and a nonsensical description, which fits the
pattern of malware-bait repos.

### Protocol libraries (the hard part we should not write ourselves)
- **TSLib** (C#, OSL-3.0), from TS3AudioBot, with Panda's TS6 patch.
- **tsclientlib** (Rust), by ReSpeak. Used by Ruadhri17's bot. TS6 support **(unverified)**.
- **@honeybbq/teamspeak** (npm), used by Mendil's native engine. Maturity **(unverified)**.
- Fallback: drive the **official TS3 client** headless, as SinusBot and Mendil Classic do. Most
  robust against protocol changes, but x86-only and heavier. The TS3 client license must be
  accepted.

## 4. Legal guardrails (Germany / EU)

Not legal advice, but these are the rules we work by:

- **SinusBot is still under copyright.** The "2013-2022" notice records publication years, not
  an expiry. Protection lasts 70 years after the author's death (§64 UrhG). Personal or
  non-commercial use does **not** make decompilation legal.
- **Functionality, ideas, command sets, workflows, UI concepts and data formats are not
  protected** (§69a(2) UrhG). We may copy *what* SinusBot does, never *how its code is written*.
- **Black-box study is allowed** (§69d(3)): anyone entitled to run the program may observe,
  study and test it while running it, e.g. web UI flows, HTTP API traffic, chat command
  behaviour.
- **Decompilation for interoperability** (§69e) is allowed only if *all* of these hold:
  - the information isn't readily available any other way (data inspection, docs, API)
  - it's limited to the parts needed (e.g. one encoded field of the library format)
  - it's used only for interoperability, not to build a program similar in its expression

  In practice: **decompile only as a last resort, only the specific routine, and document why**
  in an ADR.
- Forking candidates: OSL-3.0 (Panda/TSLib) and GPL-3.0 (Mendil) are copyleft with obligations.
  This affects our own licence choice. Decide before forking.

## 5. The migration feature (priority #1)

### Hypothesis about SinusBot's storage (all **unverified**, check on our real data)
- Audio blobs are stored under UUID/hex names, probably under `data/store/…`. They are most likely
  the **original uploaded files** (mp3/opus/m4a/…) with the metadata kept elsewhere.
- Metadata (title, artist, album, folders, playlists, UUID → track mapping) is most likely in a
  **SQLite database** in SinusBot's data directory.
- SinusBot's documented HTTP API returns the file list with metadata. That is an alternative
  source if an old instance can still be started.

### Discovery steps (before any design)
1. **Back up the full SinusBot `data/` directory** (DB plus blobs, not only the audio) from the
   server while the old install still exists. Without the DB, the UUID files lose their names.
2. Work only on a **copy**. Never point experiments at the live data.
3. `file` / `ffprobe` a sample of blobs → identify the formats.
4. `sqlite3 <db> .schema` → document the tables relevant to files, folders and playlists.
5. Write the findings into `docs/sinusbot-library-format.md`, in our own words.
6. Only if something is truly opaque: escalate per §4 (data-level analysis first, narrow
   decompilation only as a last resort, with an ADR).

### Importer shape (sketch, to refine in the PRD)
- A standalone, idempotent CLI importer: `import-sinusbot --data <dir> [--dry-run]`.
- Read-only on the source; a report of imported, skipped and broken entries; resumable.
- Golden tests against a small, **synthetic** fixture library that mirrors the real schema.
  Don't commit our real library.

## 6. Open questions (decide in the planning phase)

1. **TS server version**: is our server TS3 or TS6? This decides which protocol library is viable.
2. **Fork or fresh?** Build on Panda (C#, closest feature match, native TS6), wrap a protocol library
   in our own codebase, or start from scratch? This also decides the language and licence.
3. **Language/stack.** It follows from 2. Candidates: C# (TSLib), Rust (tsclientlib), TypeScript
   (@honeybbq/teamspeak).
4. **Library size** (GB, track count) and the formats present. This affects storage design and import
   time.
5. **Which SinusBot features we actually use** beyond the library: playlists, scripts (alone mode,
   follow-me, welcome, …), multiple instances, TTS? Collect these through sandboxed black-box study.
6. Is **SinusBot script compatibility** (the documented JS API) worth it, or just the features?
7. Auth and roles for the web UI. Panel only behind Traefik, or also direct?
8. How do we keep yt-dlp updated (auto-update vs. image rebuilds)?

## 7. Suggested first milestones

1. **M0, data safety:** back up SinusBot `data/` from the server; record checksums.
2. **M1, format discovery:** §5 discovery steps → `docs/sinusbot-library-format.md`.
3. **M2, spike:** a minimal bot that joins our TS server and plays one local file, on the chosen
   protocol library. Answers questions 1–3 empirically.
4. **M3, PRD:** feature spec from the black-box study of SinusBot plus our wishlist. Plan the
   importer first.
5. **M4, importer:** library import with tests, before playback features grow.

## 8. Reference links

- SinusBot docs (scripting API, HTTP API): https://sinusbot.github.io/docs/
- SinusBot GitHub org (archived): https://github.com/SinusBot
- TS3AudioBot / TSLib: https://github.com/Splamy/TS3AudioBot
- tsclientlib: https://github.com/ReSpeak/tsclientlib
- Panda TSLib TS6 patch notes: https://github.com/KaanBahaSever/panda/blob/main/lib/README.md
- yt-dlp: https://github.com/yt-dlp/yt-dlp
