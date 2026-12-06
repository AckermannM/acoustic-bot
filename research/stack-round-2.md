# Stack round 2: .NET vs. Rust vs. Go

> Research for ticket #18. Gathered 2026-12-06 from primary sources: library repos and source
> trees, release and commit history, PR/issue threads, CI workflows and licence files (via
> `gh api`), the GitHub Advisory Database, and the Go module proxy. Builds on #2
> (`research/ts3-protocol-libraries.md`), #4 (`research/licence-options.md`) and #5
> (`research/ssh-tui-libraries.md`) without repeating them. Anything not checked against a
> source is marked **(unverified)**. No code was compiled or run for this ticket.

## Short answer

- **.NET's TUI gap from #5 is closed.** XenoAtom.Terminal.UI (BSD-2-Clause, `net10.0`) takes a
  per-app `TerminalInstance`. XenoAtom.Terminal has a public `ITerminalBackend`, a
  `VirtualTerminalBackend(TextWriter out, TerminalSize size)`, raw-input decoding
  (`FeedInput`) and resize (`SetSize`, which raises `TerminalResizeEvent`). Since Nov 2026 it
  also runs several apps in one process, one per thread, and tests that they stay isolated. That
  is everything an SSH channel needs. Mouse and bracketed paste need a small custom backend.
- **.NET SSH Ed25519 is still missing upstream, but we can add it ourselves.** FxSsh's maintainer
  declined an Ed25519 PR (#69, 2026-11-28) because it needs a non-BCL crypto library. FxSsh 1.5
  does have a public algorithm catalog (`ConfigureHazmat`, `HostKeyCollection.Add`), so we can
  plug in an Ed25519 key algorithm on our side. That is about 200 lines of crypto glue that we
  would own.
- **Go has the most complete SSH TUI path.** Wish's `bubbletea` middleware does all of it: it
  wires session I/O into a `tea.Program` per connection, turns `window-change` into
  `tea.WindowSizeMsg`, and recovers panics per session. `x/crypto/ssh` supports `ssh-ed25519`
  natively. terminal.shop used exactly this stack: Wish, Bubble Tea and `charmbracelet/ssh`.
  Its source is no longer public, so this comes from a verbatim third-party copy (details below).
- **Go has a credible TS3 + TS6 protocol library, with one big risk.** `teamspeak-go` is MIT and
  pure Go (no cgo). It sends Opus frames, has ServerQuery and opt-in reconnect, and runs CI
  integration tests against **real TS3 and TS6 server containers**. The risk: it has one author,
  it is a 1.0 beta created in 2026-03, and it has 3 stars. Like tsclientlib, it doesn't encode
  Opus or pace frames, so we write that part.
- **Recommendation (if the M2 spike agrees):** Go now looks strongest on SSH+TUI, licence
  freedom and protocol-library features. Rust is the conservative protocol choice: older
  library, two maintainers, but its crates.io release is stale and we parse SSH input ourselves.
  .NET is viable again but still means OSL-3.0 (TSLib) plus Ed25519 glue. Run the M2 spike on
  Go/teamspeak-go first, against our own server. Plan for the bus-factor risk up front (pin it,
  be ready to fork). tsclientlib is the fallback.

## 1. .NET TUI over SSH, round 2: XenoAtom.Terminal.UI

| | Finding | Source |
|---|---|---|
| Repo / licence | `XenoAtom/XenoAtom.Terminal.UI`, BSD-2-Clause, 317 stars, 1037 of ~1042 commits by xoofx (Alexandre Mutel) | repo metadata, contributors |
| Releases | 3.12.0 (2026-11-19), 3.11.0 (2026-11-07), 3.10.0 (2026-09-22); frequent | GitHub releases |
| Target | `net10.0`, `IsAotCompatible=true`; depends on XenoAtom.Terminal 2.5.0 | `src/XenoAtom.Terminal.UI/XenoAtom.Terminal.UI.csproj`, `src/Directory.Packages.props` |
| Custom terminal per app | `public TerminalApp(Visual root, TerminalInstance? terminal = null, TerminalAppOptions? options = null)`; falls back to the static `Terminal.Instance` only when null | `src/XenoAtom.Terminal.UI/TerminalApp.cs` L299-310 |
| Run / Live on an instance | `extension(TerminalInstance instance)` exposes `Write`, `Live`, `LiveAsync`, and the run variants per instance | `src/XenoAtom.Terminal.UI/TerminalExtensions.cs` L310ff |
| Custom backend | `public TerminalInstance(ITerminalBackend backend[, TerminalOptions])`; `ITerminalBackend` is public | XenoAtom.Terminal `src/XenoAtom.Terminal/TerminalInstance.cs` L91/117, `Backends/ITerminalBackend.cs` |
| Output stream | `VirtualTerminalBackend(TextWriter? outWriter, TextWriter? errorWriter, TerminalSize initialSize, TerminalCapabilities? capabilities, bool disposeWriters)`. Its summary says it is for "tests and headless scenarios" | `Backends/VirtualTerminalBackend.cs` L12-55 |
| Input | `FeedInput(ReadOnlySpan<char>, bool isFinalChunk)` runs raw bytes "through the VT input decoder used by the real backends" (keys, escape sequences, mouse reports, bracketed paste) and keeps partial sequences across chunks. Added in 2.5.0 (PR #4, 2026-11-08) | same file; XenoAtom.Terminal release 2.5.0 notes |
| Resize | `SetSize(TerminalSize, raiseEvent)` / `SetWindowSize` publishes a `TerminalResizeEvent`. Map SSH `pty-req` and `window-change` to it | same file L119-123, L665-683 |
| Multiple sessions in one process | PR #56 (2026-11-07) "Isolate terminal apps by thread and run": thread-local dispatchers and binding managers, plus standalone terminals. `MultiAppIsolationTests` runs 8 apps concurrently, each with its own `TerminalInstance(new InMemoryTerminalBackend(...))`, and asserts they never see each other | Terminal.UI commit `903193ed`; `src/XenoAtom.Terminal.UI.Tests/MultiAppIsolationTests.cs`; XenoAtom.Terminal commit `a2aba912` "Add standalone terminals and thread-local ambient scopes" |
| Threading model | The UI loop runs on the calling thread and is single-threaded. `RunAsync` still runs the loop on the caller. So plan one dedicated thread per SSH session | `site/docs/hosting.md` "Async hosting" |

**Gaps (our glue code):**

- `VirtualTerminalBackend.EnableMouse`, `EnableBracketedPaste`, `UseRawMode` and `UseTitle` are
  no-ops that return `TerminalScope.Empty`. Alternate screen and cursor hiding *are* emitted.
  With an SSH client, raw mode is the client's job (it comes with `pty-req`), so that one is
  fine. Mouse support needs our own `ITerminalBackend` (or a wrapper) that writes the DEC
  mouse-mode sequences.
- SSH gives bytes and `FeedInput` takes `char`s. We need a UTF-8 `Decoder` that is safe across
  chunk boundaries (small, standard).
- No SSH sample exists in the repo, and we found no one hosting Terminal.UI over SSH. The design
  is sound on paper. Whether it works in practice is **(unverified)** until a spike.

**Verdict change vs. #5:** in #5, the .NET TUI-over-SSH options were Terminal.Gui (no public
I/O injection) or Spectre.Console (not a windowed TUI). Now XenoAtom.Terminal.UI is a full
retained-mode TUI with a supported way to inject I/O and isolate multiple apps. .NET goes from
"possible with custom driver work and no example" to "feasible with thin glue". It is still
behind Go (turnkey middleware) and roughly level with Rust (russh's ratatui example, where we
parse input bytes ourselves).

### .NET SSH server and Ed25519, rechecked

- **FxSsh** (MIT): v1.5 released 2026-11-27, commits up to 2026-11-29. The core still has no
  Ed25519.
  - PR #69 "Feature/add ed25519 key" (ebekker, 2026-11-27) added an opt-in `FxSsh.Ed25519`
    package built on BouncyCastle. It was **closed unmerged**.
  - Maintainer Aimeast (2026-11-28): the project "prefers to rely on the native cryptographic
    capabilities provided by the .NET platform … until official support is available,
    introducing an external cryptographic library as a core dependency may not align".
  - Another commenter points to a BouncyCastle-free Ed25519 implementation in
    `ms264556/FxSsh-AOT` (not checked).
- **The extension point exists in the release.** At the `Release v1.5` commit (`d424b248`),
  `FxSsh/Algorithms/Catalog/AlgorithmCatalog.cs` has a public `HostKeyCollection`
  (`AlgorithmCollectionBuilder<PublicKeyAlgorithm>`), configured via
  `server.Algorithms.ConfigureHazmat(...)` (README `dev`).
  - PR #69's README shows the intended use:
    `catalog.HostKeyCollection.Add("ssh-ed25519", x => new Ed25519Key(x))`. That covers both
    host keys and client keys.
  - So we can ship Ed25519 support **in our own code** (about 200 lines per PR #69's
    `Ed25519Key.cs`, plus a crypto dependency such as BouncyCastle). That is
    security-sensitive code we would own.
- **Microsoft.DevTunnels.Ssh**: unchanged since #5 (no Ed25519, no `window-change` constant).
  We did not re-scan its source.
- No new maintained .NET SSH *server* library turned up. Rebex is still commercial and
  unchecked.

## 2. Go: the Charm stack and teamspeak-go

### Bubble Tea, Lip Gloss, Wish

| | Version (date) | Licence | Notes |
|---|---|---|---|
| Bubble Tea | v2.2.0 (2026-11-26) | MIT | 46k stars. v2 module path `charm.land/bubbletea/v2` |
| Lip Gloss | v2.1.1 (2026-11-15) | MIT | 12k stars |
| Wish | v2.0.6 (2026-11-25) | MIT | 5.6k stars, `charm.land/wish/v2`, `go 1.26.0` |
| charm.land/ssh | v0.4.3 (2026-08-07) | BSD-3-Clause | Fork of `gliderlabs/ssh`, sits on `golang.org/x/crypto/ssh` |

Sources: GitHub releases and repo metadata; `charmbracelet/wish/go.mod`.

- **Wish `bubbletea` middleware** (`charmbracelet/wish/bubbletea/tea.go`):
  - creates "a new tea.Program for every connection"
  - `MakeOptions(sess)` sets `tea.WithInput`/`tea.WithOutput` to the session, so Bubble Tea's
    own input parser handles keys. Unlike russh + ratatui, we don't parse bytes ourselves.
  - reads `sess.Pty()` window changes and calls `program.Send(tea.WindowSizeMsg{...})`
  - refuses sessions without a PTY
  - recovers panics in the resize goroutine so one session can't take down the server
  - `MiddlewareWithProgramHandler` exposes the `tea.Program`, so we can push bot events
    (now-playing changes) into a session with `p.Send()`.
- **Ed25519**: `golang.org/x/crypto/ssh/keys.go` defines `KeyAlgoED25519 = "ssh-ed25519"` and
  `KeyAlgoSKED25519` (FIDO keys). Native, no extra dependency.
- **Auth mapping**: `wish.WithPublicKeyAuth(func(ctx ssh.Context, key ssh.PublicKey) bool)` and
  `WithPasswordAuth` / `WithKeyboardInteractiveAuth`. Store the User on `ctx`.
- **Security track record**:
  - `golang.org/x/crypto` has 13 advisories published on 2026-06-25, several of them critical
    for the SSH server side (e.g. GHSA-x527-x647-q7gg, "VerifiedPublicKeyCallback permissions
    skip enforcement"; GHSA-vgwf-h737-ff37, server deadlock), plus older ones (GHSA-v778-237x-gjrc
    on `PublicKeyCallback` misuse, 2024).
  - Wish has one: GHSA-xjvp-7243-rg9h (SCP path traversal, 2026-04; we would not enable SCP).
  - The picture is the same as for russh in #5: active scrutiny, pre-auth attack surface, and
    we have to track updates. `x/crypto` at least has the Go security team behind it.
- Charm's own **Soft Serve** (git server over SSH, MIT, 7.3k stars) is built on the same stack:
  `charm.land/wish/v2`, `charm.land/bubbletea/v2`, `charm.land/ssh` (its `go.mod`).

### terminal.shop: what can be verified

- `github.com/terminaldotshop/terminal` is **no longer public**. The GitHub API returns 404, and
  the Go module proxy returns "could not read Username … If this is a private repository"
  for `github.com/terminaldotshop/terminal/go`.
  - The `terminaldotshop` org now has only SDKs (Apache-2.0, generated) and side projects.
- `james-yap/terminaldotshop-go` (MIT header, 2025-04-15, "A clone of terminal.shop's Go
  module") contains the original code. Its `cmd/ssh/main.go` imports
  `github.com/terminaldotshop/terminal/go/pkg/tui` and `.../pkg/resource`, so it came from that
  repo. It shows:
  - `wish.NewServer` with `bubbletea.Middleware`, `activeterm.Middleware`, `logging` and
    `recover` middleware, built on `charmbracelet/ssh`
  - public-key auth used as identity (key fingerprint → account), keyboard-interactive for
    anonymous users
  - a plain `net/http` listener next to it
  - Versions in its `go.mod`: wish v1.4.0, bubbletea v0.26.1, lipgloss v0.10.1-pre, huh v0.3.0
    (2024 era). `pkg/tui/` holds about 25 Bubble Tea screens (shop, cart, payment, orders,
    subscriptions, resize handling).
- **What this shows about production use:** a public, commercial SSH storefront (real payments
  via Stripe, per the `stripe-go` dependency) ran Wish + Bubble Tea, with SSH key = identity.
  That is the same pattern we want for Users.
- **Unverified:** what terminal.shop runs *today*. The evidence is a 2024-era third-party copy,
  not the live repo.

### teamspeak-go (HoneyBBQ)

| | Finding | Source |
|---|---|---|
| Licence | MIT | repo `LICENSE`, README |
| Created / activity | 2026-03-19; last push 2026-12-03 | repo metadata |
| Maturity | Latest `v1.0.0-beta.27` (2026-11-28, pre-release); betas roughly weekly. README: "`go get` without a version still picks v0.2". 3 stars. Contributors: HoneyBBQ (284 commits), dependabot (19), so **bus factor 1** | releases, contributors, README |
| Dependencies | `curve25519-voi`, `tink-go/v2`, `x/crypto`. Pure Go, "No CGO, no proprietary SDK" | `go.mod`, README |
| Send voice | `c.SendVoice(frame, teamspeak.CodecOpusMusic, client.VoiceOptions{})` takes **one already-encoded Opus frame** per call. "It does not encode or decode audio … The client does no pacing, so the caller sends frames in real time". An empty frame ends speech | `docs/guide.md` "Sending voice" |
| Codecs | `CodecOpusVoice` (mono) and `CodecOpusMusic` (stereo); whispers supported | same |
| Receive voice | `VoiceReceiver` with seq and timestamps, for our own jitter buffer | same |
| Reconnect | Opt-in, "tuned for TeamSpeak's antiflood ban"; flood-control middleware | README, `docs/flood-control.md` |
| Identity | Generate, import, export, upgrade (`identity.Generate(ctx, 8)`) | README |
| ServerQuery | TCP, SSH, WebQuery (marked experimental) | README packages table |
| TS6 path | README compatibility table: TS6 voice protocol, ServerQuery, screen-share signalling. **CI runs integration jobs against TS3 and TS6 server container images**, pinned by digest and kept current by Dependabot | README, `.github/workflows/ci.yml` (jobs `images`, `integration` matrix TS3/TS6) |
| Engineering signals | golangci-lint, public-API report check, CodeQL, OSV-scanner, govulncheck, OpenSSF Scorecard, Codecov; tests on the two newest Go releases (1.26, 1.27) | `.github/workflows/*`, `docs/compatibility.md` |
| Provenance | "Our understanding of the voice protocol was first informed by TSLib"; error and permission tables come from `tsdeclarations` (MIT, attributed in `THIRD_PARTY_NOTICES.md`). It calls itself an "independent implementation" | README Acknowledgments |
| Sibling | `teamspeak-js` (#2) makes "the same decisions and use[s] the same names" | `docs/compatibility.md` |

**Risks:**

- One author, beta, near-zero adoption signal. If HoneyBBQ stops, we own a full protocol
  stack. Mitigations: it is MIT, so we can fork. The TS3/TS6 integration tests come with it, and
  its tests are its own regression harness.
- "Informed by TSLib" (OSL-3.0): the README calls it an independent implementation. Whether
  any code was ported is **(unverified)**. If it ever turned out to be a TSLib translation, the
  OSL question from #4 would come back.
- No real-world connection was attempted here. The TS6 claim rests on its CI, not on our server.

## 3. Side by side

| | **.NET** | **Rust** | **Go** |
|---|---|---|---|
| **TS3 protocol lib** | TSLib (`Splamy/TS3AudioBot@develop`), OSL-3.0, vendored source, TS6 via `develop`. Most complete bot pipeline (encoder + timer) [#2] | tsclientlib `master` (git dep), MIT/Apache-2.0, two maintainers, last crate 2021; no ServerQuery [#2] | teamspeak-go 1.0 beta, MIT, pure Go, TS3+TS6 integration-tested in CI, ServerQuery; one author (above) |
| **Opus encode + 20 ms pacing** | **Provided** by TSLib (`EncoderPipe` + `PreciseTimedPipe`, native libopus) [#2] | **Ours.** `audiopus`/`opus` bindings to libopus, or let FFmpeg emit Ogg/Opus and demux | **Ours.** `hraban/opus` (MIT, cgo + system libopus, "no cross compiling" per its README), the Concentus Go port (pure, BSD-style, ~40-50% of libopus speed per its README), or FFmpeg Ogg/Opus + `pion/webrtc/pkg/media/oggreader` (MIT, pure Go) |
| **SSH server** | FxSsh (MIT, one maintainer); Ed25519 only via our own catalog plug-in | russh (Apache-2.0), Ed25519 native; 28 advisories, mostly 2026 [#5] | `x/crypto/ssh` via `charm.land/ssh` + Wish (MIT/BSD-3); Ed25519 native; Go security team; x/crypto advisory batch 2026-06 |
| **TUI over SSH** | XenoAtom.Terminal.UI on a per-session `TerminalInstance` + `VirtualTerminalBackend`; we write the backend glue (UTF-8, resize, mouse); no example exists | ratatui over russh, official examples; **we parse input bytes into keys** [#5] | Wish `bubbletea` middleware: per-session program, input parsing and resize built in; production precedent (terminal.shop, Soft Serve) |
| **FFmpeg / yt-dlp as processes** | `System.Diagnostics.Process` (or CliWrap) | `tokio::process` | `os/exec` |
| **Web/API** | ASP.NET Core (MIT): auth, OpenAPI, SignalR in the box | axum 0.8 (MIT, tokio): leaner, more assembly needed | `net/http` (with 1.22+ pattern routing) or chi (MIT); websockets via a library |
| **Licence (per #4)** | TSLib → project effectively **OSL-3.0**; AGPL excluded | free choice; #4 suggests AGPL-3.0 | free choice (all MIT/BSD/Apache deps); same as Rust |
| **Tests / reproducible builds** | `dotnet test`; `Deterministic` compiler option (docs); NuGet lock files opt-in **(unverified as default)** | `cargo test`; `Cargo.lock`; path remapping needed for bit-identical builds, `trim-paths` still unstable **(unverified)** | `go test` (race detector, fuzzing built in); `go.sum`; `-trimpath`; Go toolchain itself is reproducible ("Perfectly Reproducible, Verified Go Toolchains", go.dev/blog/rebuild) |
| **Container** | Self-contained or AOT (Terminal.UI is AOT-compatible); needs libopus | single static binary (if libopus is static or not needed) | single static binary if no cgo; cgo libopus breaks that |

### Where each stack makes us write and own core code

- **.NET:** the SSH↔XenoAtom backend adapter, Ed25519 key algorithm (crypto) for FxSsh,
  vendoring TSLib and porting the Panda fixes we need (#2 open question), and reconnect policy
  (it lives in TS3AudioBot, not TSLib). The audio send path is given.
- **Rust:** the Opus encode + 20 ms real-time send loop, the SSH input byte → key-event parser,
  and ServerQuery if we ever need it. Track the tsclientlib git `master` and russh advisories.
- **Go:** the Opus encode + 20 ms real-time send loop, which is the same work as in Rust. Pick
  an encoder path (cgo libopus vs. pure Go vs. FFmpeg-encoded Ogg). There is a standing risk we
  might have to fork and own `teamspeak-go` itself.

The "FFmpeg encodes Opus, we only demux Ogg and pace packets" option works in every stack. It
keeps libopus out of our process and our image build, apart from FFmpeg's own build. Whether
FFmpeg's `libopus` encoder with `-frame_duration 20` gives packets TeamSpeak accepts as
`OpusMusic` is **(unverified)**. Test it in M2.

## Caveats

- Nothing was built or connected. "Feasible" for XenoAtom over SSH and "works with TS6" for
  teamspeak-go rest on source reading and the projects' own CI.
- terminal.shop evidence is a third-party copy of a now-private repo.
- Download counts for Go modules aren't published, so maturity is judged by stars, commits and
  CI only.
- Reproducible-build rows for .NET and Rust are from memory plus one docs grep. They weren't
  checked in depth.

## Open questions surfaced

1. **teamspeak-go bus factor**: are we willing to depend on (and maybe fork) a one-author beta
   protocol library? Ask the author about roadmap and stability, or decide our fork policy up
   front.
2. **Opus path**: does FFmpeg-encoded Ogg/Opus (20 ms frames) play correctly as `OpusMusic`, or
   do we need an in-process encoder? This applies to Rust and Go, and it shapes the image build.
3. If .NET stays in the race: write an `SshTerminalBackend` for XenoAtom (mouse and paste
   sequences) and an Ed25519 FxSsh plug-in, and choose a crypto library for the latter.

## Sources

- XenoAtom.Terminal.UI: https://github.com/XenoAtom/XenoAtom.Terminal.UI (`TerminalApp.cs`,
  `TerminalExtensions.cs`, `site/docs/hosting.md`, `Tests/MultiAppIsolationTests.cs`, commit
  `903193ed`, releases)
- XenoAtom.Terminal: https://github.com/XenoAtom/XenoAtom.Terminal (`Backends/VirtualTerminalBackend.cs`,
  `TerminalInstance.cs`, release 2.5.0, commits `a2aba912`, `82bb4045`)
- FxSsh: https://github.com/Aimeast/FxSsh (PR #69 and comments; `FxSsh/Algorithms/Catalog/AlgorithmCatalog.cs`
  at `d424b248`; README on `dev`)
- Charm: https://github.com/charmbracelet/wish (`bubbletea/tea.go`, `go.mod`),
  https://github.com/charmbracelet/bubbletea, https://github.com/charmbracelet/lipgloss,
  https://github.com/charmbracelet/ssh, https://github.com/charmbracelet/soft-serve (`go.mod`)
- `golang.org/x/crypto/ssh/keys.go` (https://github.com/golang/crypto)
- GitHub Advisory Database, `ecosystem=go` for `golang.org/x/crypto` and
  `github.com/charmbracelet/wish` (queried 2026-12-06)
- terminal.shop: https://github.com/terminaldotshop (org listing),
  https://proxy.golang.org (module lookup), https://github.com/james-yap/terminaldotshop-go
  (`cmd/ssh/main.go`, `go.mod`)
- teamspeak-go: https://github.com/HoneyBBQ/teamspeak-go (README, `go.mod`, `docs/guide.md`,
  `docs/compatibility.md`, `.github/workflows/ci.yml`, releases, contributors)
- Opus: https://github.com/hraban/opus (README), https://github.com/lostromb/concentus (README,
  LICENSE), https://github.com/pion/webrtc (`pkg/media/oggreader`)
- Web: https://github.com/dotnet/aspnetcore, https://github.com/tokio-rs/axum (v0.8.9),
  https://github.com/go-chi/chi
- Builds: https://go.dev/blog/rebuild;
  https://learn.microsoft.com/en-us/dotnet/csharp/language-reference/compiler-options/code-generation
