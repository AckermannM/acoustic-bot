# Go, a fresh codebase, and AGPL-3.0-or-later

acoustic-bot is written from scratch in **Go** on the **teamspeak-go** protocol library, and
licensed **AGPL-3.0-or-later**. Go has the only turnkey embedded SSH TUI (Wish + Bubble Tea,
native Ed25519), an MIT protocol library CI-tested against real TS3 and TS6 servers, and
reproducible static builds; the permissive dependency tree leaves the licence free, and AGPL
gives the network copyleft we wanted from OSL-3.0 without blocking GPL code. The choice is
**gated by a spike** on our own TS3 server ("Protocol spike: Go + teamspeak-go on our TS3
server"); if teamspeak-go fails it, we fall back to **Rust + tsclientlib** without reopening the
rest of this decision.

**Gate passed** (2026-12-06, teamspeak-go `v1.0.0-beta.27` on our TS3 3.13.8 server): connect, join,
3 minutes of clean FFmpeg-encoded `OpusMusic` with our own pacing, and reconnect after a kick.
No Opus fallback was needed. See the spike's resolution (#20).

Research: TS3 protocol libraries (#2), Panda as a fork base (#3), licence options (#4), SSH/TUI
libraries (#5), stack round 2 (#18). Decided in "Licence, stack and fork vs. fresh" (#12).

## Considered Options

- **Fork Panda (C#, OSL-3.0):** no local-file Library to carry the SinusBot import, no tests or
  CI, a single maintainer, and it would force OSL-3.0.
- **.NET on TSLib:** the most complete audio pipeline (Opus encoding and pacing built in), but
  TSLib forces OSL-3.0, hasn't been released since 2021 (we'd vendor and maintain it), and FxSsh
  needs our own Ed25519 crypto code.
- **Rust on tsclientlib:** permissive and older, with two maintainers, but a stale crates.io
  release, no ServerQuery, and SSH input parsing left to us. Kept as the fallback.
- **OSL-3.0 / MPL-2.0 / EUPL-1.2:** OSL blocks GPL reuse and gains nothing without TSLib; MPL has
  no network clause; EUPL is less familiar for the same effect as AGPL.

## Consequences

- **teamspeak-go has a bus factor of 1.** We pin an exact version, keep it behind our own
  voice-platform interface (the same seam TS6 and Discord will use), and fork it (MIT) with its
  TS3/TS6 integration tests if the author goes quiet for about 3 months or a blocking bug stays
  unfixed.
- **Opus encoding and 20 ms pacing are ours.** First choice: FFmpeg encodes Ogg/Opus in 20 ms
  frames and our Go code only demuxes and paces packets, keeping the binary pure Go and static.
  Fallbacks: cgo libopus, then the pure-Go Concentus port.
- **AGPL §13:** the bot must offer its source to network users: a link in the web UI and a chat
  command that prints it.
