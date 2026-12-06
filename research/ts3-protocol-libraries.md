# TS3 protocol libraries: TSLib vs. tsclientlib (and others)

> Research for ticket #2. Gathered 2026-12-06 from primary sources: the GitHub repos and their
> source trees, commit/issue history (via `gh api`), crates.io, NuGet, npm and TeamSpeak's own
> version manifest. Anything not checked against a source is marked **(unverified)**.

## Short answer

- **TSLib (C#, OSL-3.0)** is the most complete *bot-oriented* library: it ships the whole send
  path (libopus encoder pipe + precise 20 ms timer pipe), identity generation and level
  upgrading, and a ServerQuery client. Its `develop` branch already connects to TS5/TS6
  servers per the maintainers. Weak points: copyleft licence, no release since 0.12.0 (2021),
  NuGet package stuck at 1.0.1 (2019), so you consume it as vendored source.
- **tsclientlib (Rust, MIT OR Apache-2.0)** is the cleanest *licence* and has built-in
  reconnect and identity upgrade, but it is a lower-level voice client: you encode Opus and pace
  frames yourself, there is no ServerQuery, and the crates.io release (0.2.0, 2021-05) lacks the
  TS5/TS6 licence fix, so you need a git dependency on `master`. The README still calls it
  "work in progress".
- Both are maintained by the **same two people** (Splamy, Flakebi; ReSpeak) and share the
  `tsdeclarations` protocol data, so their TS6 paths are linked. Activity in 2026 is light
  maintenance, not feature work.
- A serious third candidate appeared in 2026: **@honeybbq/teamspeak** (TypeScript, MIT) and its
  sibling **teamspeak-go**, explicitly TS3 + TS6, very active, but one author and still 1.0 beta.
- **Headless official TS3 client** stays the robustness baseline, but it is x86_64-only,
  proprietary, closed and its last release is 3.6.2.

**Recommendation (if the evidence holds in the M2 spike):** pick between TSLib and
tsclientlib on licence/stack first. If OSL-3.0 is acceptable, TSLib (`develop`) is the
shorter path to "plays music in a channel". If we want a permissive licence or Rust,
tsclientlib `master` works but we write the audio send loop (encoder + timer) and
reconnect-policy glue ourselves. Either way, test against *our* server version in the spike
(brief §6 Q1) before committing.

## Comparison

| | TSLib (Splamy/TS3AudioBot `develop`) | tsclientlib (ReSpeak) | @honeybbq/teamspeak | Official TS3 client, headless |
|---|---|---|---|---|
| Language | C#, `net10.0` | Rust, tokio 1 | TypeScript, Node ≥ 22.12 | Native binary + C plugin SDK |
| Licence | OSL-3.0 (copyleft, incl. "network use is distribution" clause) | MIT OR Apache-2.0 | MIT | Proprietary EULA |
| Latest release | Bot 0.12.0 (2021-04-02); NuGet `Splamy.TSLib` 1.0.1 (2019-11-18) | crates.io 0.2.0 (2021-05-12) | npm 1.0.0-beta.32 (latest, 2026-11-28) | 3.6.2 (linux x86_64 only) |
| Last commit | 2026-08-24 (Nix flake, deps); .NET 10 port 2026-05 | 2026-07-22 (AudioQueue fix) | 2026-12-03 | n/a |
| Send voice | Yes, full pipeline: `EncoderPipe` (libopus via P/Invoke, OpusVoice/OpusMusic) + `PreciseTimedPipe` | Yes, `Connection::send_audio(OutPacket)` takes **already-encoded** Opus; encoding/timing is caller's job (example uses `audiopus`, 48 kHz, 20 ms frames) | Yes, Opus codecs 4/5 + whisper; no Opus encoder dependency, so encoding is presumably caller's job **(unverified)** | Yes, via plugin feeding the client's capture device |
| Identity / security level | `IdentityData.GenerateNewIdentity(level)`, `ImproveSecurity(level)` | `Identity::create()`, auto-increases level when the server demands it | `generateIdentity`, import/export/upgrade | Client handles it |
| Reconnect | Not in TSLib; implemented in the bot (`TS3AudioBot/Ts3Client.cs`) | Built in: reconnects on timeout / server shutdown, keeps channel and mute state; not on kick/ban. README text saying reconnect is missing is stale. | Opt-in reconnect tuned for antiflood | Client handles it |
| Chat / commands | Yes (generated command set) | Yes (generated from tsdeclarations) | Yes, typed | Via plugin API |
| ServerQuery | Yes, `TsQueryClient` | **No** | Yes (TCP, SSH, WebQuery) | n/a |
| TS5/TS6 servers | `develop` parses licence block type 8; maintainers report TS6 works when built from `develop` | `master` parses `Ts5Server` licence block; maintainer connected to beta.voice.teamspeak.com; **not in the 0.2.0 crate** | Advertised TS3 + TS6, incl. TS6 screen share | TS3 client can join TS6 servers? **(unverified)** |
| Maintainers | Splamy (934 commits), Flakebi (141) | Flakebi (493), Splamy (36) | HoneyBBQ (380), essentially solo | TeamSpeak Systems |

## Details and sources

### TSLib (C#)

- Lives inside `Splamy/TS3AudioBot` as `TSLib/`; repo licence OSL-3.0, csproj
  `PackageLicenseExpression` OSL-3.0, description "A free and open source TeamSpeak 3 and 5
  client library. Can connect as normal voice or query client" (`TSLib/TSLib.csproj` on
  `develop`).
- **Branches matter.** `master` last changed 2025-04-10 (typo PR); `develop` is 77 commits ahead
  (`gh api repos/Splamy/TS3AudioBot/compare/master...develop`) and is where the .NET 10 port
  (PR #1080, 2026-05-10) and Nix flake (PR #1086, 2026-08-24) landed. `version.txt` on develop:
  `0.13.0-alpha`.
- **TS6:** `develop`'s `TSLib/Full/License.cs` has `case 8:` parsing a `Ts5ServerLicenseBlock`.
  In TS3AudioBot issue #1076 (Feb 2026, TS6 "Invalid license block type 8"), Flakebi: *"This has
  been fixed on the develop branch some time ago … Using commit cb64b61a … I can connect to TS6
  servers without problems"*; a user confirmed. Same in #1074, #1069 and #1021 (ts-native
  server). The prebuilt nightlies are stale/broken, so build from source.
- **Panda's patch** (`KaanBahaSever/panda/lib/README.md`, `lib/tslib-ts6.patch`) is based on
  commit `a69a38d8` = the **master** tip (2025-04-10), which is 2 commits ahead of / 77 behind
  `develop`. Its licence-block-8 change re-implements what `develop` already has. Its other
  fixes (pass on connect refusal errors from `TsFullClient.Connect`, `initserver` nickname not
  overwriting server name, away-message clearing in `Book.cs`, `netstandard2.1` target) might
  still be needed on develop **(unverified)**.
- Audio: `TSLib/Audio/EncoderPipe.cs` (OpusVoice → `Application.Voip`, 16 kbit/s default;
  OpusMusic → `Application.Audio`, 32 kbit/s default, bitrate settable),
  `PreciseTimedPipe.cs`/`PreciseAudioTimer.cs` for pacing; `Audio/Opus/` wraps native libopus
  (needs `libopus` installed: README asks for `libopus-dev`).
- Identity: `TSLib/Full/IdentityData.cs` (`GenerateNewIdentity(int securityLevel = 8)`,
  `ImproveSecurity`, `GetSecurityLevel`). The bot raises the level on demand in
  `TS3AudioBot/Ts3Client.cs`.
- Reconnect: only in `TS3AudioBot/Ts3Client.cs` (`reconnectCounter`, `ReconnectType`), so an
  app using TSLib directly writes its own.
- Packaging: NuGet `Splamy.TSLib` only has 1.0.0/1.0.1 (2019-11-18). Expect to vendor the source
  (like Panda does). Protocol data is in the `TSLib/Declarations` git submodule
  (`ReSpeak/tsdeclarations`).

### tsclientlib (Rust)

- `ReSpeak/tsclientlib`, licence MIT OR Apache-2.0 (README, every `Cargo.toml`; CHANGELOG 0.2.0:
  "Now licensed under MIT/Apache 2.0 (previously under OSL 2.0)").
- Releases: tags `0.1.0` (2019) and `v0.2.0`; crates.io `tsclientlib`/`tsproto` 0.2.0 published
  2021-05-12, nothing since. CHANGELOG "Unreleased" lists only the switch to `tracing` and
  dependency updates. Commits since 2023 are dependency updates, lint fixes, a DNS resolver fix
  (2024-06), a P-256 padding fix (2026-06) and an AudioQueue fix (2026-07-22).
- README: *"currently a work in progress so don't expect everything to work … Some features like
  automatic reconnects are not yet there."* The code contradicts the reconnect part:
  `tsclientlib/src/lib.rs` documents that `Connection` *"will reconnect automatically when the
  connection times out. It will not reconnect when the client is kicked or banned"*, and
  CHANGELOG 0.2.0 lists "Try to reconnect infinitely after a timeout", "Keep channel and muted
  state when reconnecting".
- **TS6:** `tsproto/src/license.rs` handles `LicenseBlockType::Ts5Server = 8` (commits "Add
  support for new license block" 2022-05, "Properly support TS5 server licenses" 2023-03, both
  after 0.2.0). Issue #37 "Cannot connect to TeamSpeak 6" (2025-10): Flakebi says the fix *"is on
  the master branch that is not in 0.2"* and that master connects to beta.voice.teamspeak.com.
  So use a **git dependency**, not crates.io.
- Audio: `send_audio` takes an `OutPacket` built from `AudioData::C2S { codec, data }` (pre-encoded
  Opus). The `audio` feature (`audiopus 0.3.0-rc.0`) is for the *receive* side (`AudioHandler`:
  decode, jitter, loss). The send example (`examples/audio_utils/audio_to_ts.rs`) uses
  `audiopus::Encoder` (48 kHz, mono, Voip, 20 ms frames). A music bot would use stereo
  `OpusMusic` and its own 20 ms pacing.
- Identity: `Identity::create()`; the connection emits `IdentityLevelIncreasing` /
  `IdentityLevelIncreased` and upgrades automatically when the server needs a higher level.
- No ServerQuery client. Text messages and all other commands come from the generated
  declarations.
- Open issues worth knowing: #39 (2026-05) hickory-proto security advisory needs an upgrade
  (master has since moved to `hickory-* 0.26`; whether that closes it is **unverified**); #43
  (2026-10) a cancelled pending connection can leave a server slot occupied; #40 (2026-05)
  connecting fails against a server with no valid licence (closed, could not reproduce).
- Used in practice by `Ruadhri17/teamspeak-music-bot` (brief §3).

### @honeybbq/teamspeak (TypeScript) and teamspeak-go

- `HoneyBBQ/teamspeak-js`, MIT, created 2026-03-25, last push 2026-12-03, 14 stars, 380 of ~430
  commits by the author. npm: created 2026-10-16, latest `1.0.0-beta.32` (2026-11-28). README:
  TS3 and TS6, send/receive Opus voice and whispers, ServerQuery over TCP/SSH/WebQuery, file
  transfer, TS6 screen share, identity generate/import/export/upgrade, opt-in reconnect. Only
  runtime dependency is `@noble/curves`, so no Opus encoder is bundled.
- Same author publishes `HoneyBBQ/teamspeak-go` with the same feature description (Go, not on
  our .NET/Rust shortlist).
- Feature claims are from the README only; not checked in source **(unverified)**. Bus factor
  of one and beta status are the main risks. Used by Mendil's "native" engine (brief §3).

### Baseline: drive the official TS3 client headless

- TeamSpeak's manifest (`https://www.teamspeak.com/versions/client.json`) lists 3.6.2 for
  Windows, macOS and **linux x86_64 only**; no ARM build.
- This is how SinusBot works (brief §3: `libsoundbot_plugin.so`) and Mendil "Classic". Needs a
  virtual display/audio setup and the TS3 client EULA to be accepted **(details unverified)**.
- Pro: protocol changes are TeamSpeak's problem, as long as they keep shipping TS3 clients that
  can connect to current servers. Con: closed binary, x86-only, heavier (~300 MB per brief),
  harder to containerise and to test, and the client's long-term future is **unverified**
  (release date of 3.6.2 not checked).

## Caveats

- No connection was attempted from this research; all "works with TS6" statements come from
  maintainers' issue comments. The M2 spike must confirm against our server.
- "TS6 support" here only means the handshake/licence part. Newer TS6-only features (e.g.
  screen share) are only claimed by @honeybbq/teamspeak.
- Licence implications of OSL-3.0 (its §5 external-deployment clause covers network use) need
  a decision before forking or vendoring TSLib (brief §4).

## Open questions surfaced

1. Which of Panda's TSLib fixes are still missing from `Splamy/TS3AudioBot@develop`?
2. Do we accept OSL-3.0 (incl. network-use clause) for our own codebase? This gates TSLib.
3. Should @honeybbq/teamspeak / teamspeak-go be on the stack shortlist despite brief §6 Q3
   naming .NET or Rust?
