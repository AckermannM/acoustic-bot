# SSH server and TUI libraries: .NET vs. Rust

Ticket: AckermannM/acoustic-bot#5. Researched 2026-12-06 against library repos, package
registries (NuGet, crates.io), and the GitHub Advisory Database. Anything marked
**(unverified)** could not be checked against a primary source.

## Question

How well can each candidate stack host an **embedded SSH server** that drops connecting Users
into a TUI (no system shell), with key/password auth mapped to our Users? Compare maturity,
licence, PTY/resize handling and maintenance.

## Short answer

- **Rust has a working, documented path today.** `russh` (server) plus `ratatui` (TUI) is
  shown working together in russh's own repo: `russh/examples/ratatui_app.rs` and
  `ratatui_shared_app.rs`. It covers per-connection terminals, `pty_request` sizing and
  `window_change_request` resize. Both crates are permissively licensed and actively released.
- **.NET can do it, with more custom glue and a key-type gap.** The two maintained, free .NET
  SSH *server* libraries (FxSsh, Microsoft.DevTunnels.Ssh) **do not support `ssh-ed25519` user
  keys**. Terminal.Gui v2 is bound to the process terminal. Hosting one TUI per SSH session
  needs a custom driver, and there is no example of one. Spectre.Console accepts custom
  input/output per console instance, but it is a widgets-and-prompts library, not a windowed
  TUI framework.
- **Recommendation:** if an SSH TUI is a must-have, it counts as a point for Rust in the stack
  decision. On .NET, plan a spike: FxSsh + Spectre.Console (or a custom Terminal.Gui driver),
  and accept RSA/ECDSA-only user keys or contribute Ed25519 upstream.

## Comparison

| | Rust: russh | .NET: FxSsh | .NET: Microsoft.DevTunnels.Ssh |
|---|---|---|---|
| Role | SSH client **and server** | SSH **server** only | SSH client and server |
| Licence | Apache-2.0 [1] | MIT [5] | MIT [8] |
| Latest release | 0.66.1, 2026-12-05 [2] | 1.5.0, 2026-11-27 [6] | 3.12.42, 2026-08-24 [9] |
| Downloads | ~12.6 M (crates.io) [2] | ~126 k (NuGet) [6] | ~298 k (NuGet) [9] |
| Maintainers | Eugeny (515 commits) plus a long tail [1] | Essentially one (Aimeast, 96 commits) [5] | Microsoft team (jasongin et al.) [8] |
| Auth hooks | `auth_none`, `auth_password`, `auth_publickey_offered`, `auth_publickey`, `auth_openssh_certificate`, `auth_keyboard_interactive` [3] | `publickey`, `password`, opt-in `none` [7] | `SessionAuthenticating` event, switching on `AuthenticationType` [10] |
| Ed25519 user keys | Yes (`ed25519-dalek`, `ssh-key`) [4] | **No.** Its integration test `Unsupported_ed25519_key_is_rejected_without_breaking_the_server` checks this [7] | **No.** `SshAlgorithms.cs` lists RSA-SHA2 and ECDSA only [10] |
| `pty-req` | `pty_request` handler (cols, rows, modes) [3] | `PtyRequestMessage`, `PtyArgs` [7] | `ChannelRequestTypes.Terminal = "pty-req"` [10] |
| `window-change` | `window_change_request` handler [3] | `WindowChangeMessage`, `WindowChangeArgs` [7] | **No constant.** Must be handled as a raw channel request **(unverified that this works)** [10] |
| TUI example | `ratatui_app.rs`, `ratatui_shared_app.rs` in repo [3] | None found. The repo ships its own Unix/ConPTY classes for real shells [7] | None. README lists "connecting to a shell" and "rendering a terminal" as not implemented [8] |

Commercial option: Rebex (`Rebex.FileServer` on NuGet, ~533 k downloads) includes an SSH
server. Licence terms, pricing and its virtual-shell/PTY API **(unverified)**. It conflicts
with the brief's "no vendor licence dependency" motivation anyway.

`SSH.NET` (MIT, active, 2026.0.1 on 2026-11-14) is **client only**, so it is not a candidate.

### TUI frameworks

| | Rust: ratatui | .NET: Terminal.Gui v2 | .NET: Spectre.Console |
|---|---|---|---|
| Licence | MIT [11] | MIT [13] | MIT [16] |
| Latest stable | 0.30.2, 2026-06-19 (~79 M downloads) [11][12] | 2.6.0, 2026-11-21 [13] | 0.57.2 (still 0.x; GitHub tags these as pre-release) [16] |
| Kind | Immediate-mode widgets, you own the event loop | Full windowed TUI (views, focus, mouse, dialogs) | Rich output, prompts and live displays. Not a windowed app framework |
| Render to an arbitrary stream | **Yes.** `CrosstermBackend<W: io::Write>`, so the russh example wraps the channel in a `Write` impl [3] | **Not with the public API.** `ApplicationImpl(IComponentFactory)` constructors are `internal`. `AnsiOutput`/`AnsiInput` bind to the process terminal through `TerminalDevice` (stdin/stdout or `/dev/tty`) [14] | **Yes.** `AnsiConsoleSettings.Out` (`IAnsiConsoleOutput`) and `.In` (`IAnsiConsoleInput`) per console instance. Set `Interactive = Yes` explicitly [17] |
| Resize | `Viewport::Fixed` + `terminal.resize(rect)` from the SSH handler [3] | Size detection, including a `CSI 18t` query mode that "works over SSH", but only for the process's own terminal [15] | Width/height come from the `IAnsiConsoleOutput` implementation. You supply them **(unverified how live layouts react mid-render)** |
| Multiple sessions per process | Yes, one `Terminal` per connection (`ratatui_shared_app.rs`) [3] | v2 is "instance-based" (`Application.Create()`), "multiple application contexts" [14]. With no public way to inject I/O, though, this does not reach SSH sessions | Yes, one `IAnsiConsole` per session |
| Extension point | n/a | `DriverRegistry.Register(DriverDescriptor)` is public and takes a factory `Func`. A custom SSH driver is *possible*, but the registry is global and keyed by name, so routing per session needs extra plumbing **(unverified, no known example)** [14] | n/a |

## Detail and evidence

### Rust: russh + ratatui

- `russh/examples/ratatui_app.rs` (276 lines) [3]:
  - wraps the channel `Handle` in a `TerminalHandle` that implements `std::io::Write`
  - builds `Terminal<CrosstermBackend<TerminalHandle>>` with `Viewport::Fixed`, one per
    connection
  - resizes in both `pty_request` and `window_change_request`
  - reads keys from the `data` callback as raw bytes
  - The example accepts every public key; real code maps the key to a User in `auth_publickey`.
- Input caveat: in that example, input arrives as raw bytes in `data()`. Turning escape
  sequences into key events is our job. crossterm's event reader works on the local TTY, not
  on an arbitrary byte stream **(unverified: check whether a crate such as `termwiz`'s input
  parser or crossterm internals can be reused)**. The example matches single bytes (`b"q"`).
- Crypto backend: `aws-lc-rs` by default, `ring` optional [4]. MSRV is 1.89 [4].
- **Maintenance/security signal:** the GitHub Advisory Database lists **28 advisories for
  russh**, 24 of them published in 2026 (e.g. pre-auth DoS via unbounded allocation in
  keyboard-interactive, CVE-2026-42189; pre-auth panic on an all-zero Curve25519 value,
  CVE-2026-73430; post-auth panic via `pty-req` with more than 130 mode records,
  CVE-2026-73489) [18]. Read both ways: the code gets active scrutiny and fast fixes, and it is
  pre-1.0 attack surface that must be kept current. Several of these are server-side and
  reachable before auth.
- Pre-1.0: 0.65.x → 0.66.0 within about two weeks [2]. Expect API churn on upgrades.

### .NET: FxSsh

- Server-only. Supports `session` (exec, shell), port forwarding, subsystems and an SFTP
  subsystem. Tested against OpenSSH 9.5p1/9.9p1 and PuTTY 0.82 [7].
- Algorithms: RSA-SHA2 and ECDSA host/user keys. KEX includes curve25519 and the ML-KEM hybrid.
  **No Ed25519 signatures**, and its own tests assert that Ed25519 keys are rejected [7].
- It has `PtyRequest`/`WindowChange` messages and events. Its `Services/Pty` classes spawn real
  shells (Unix PTY, ConPTY). We would ignore those and pipe the channel into our TUI.
- Active (commits up to 2026-11-29), but effectively one developer [5]. The repo describes
  itself as an early codebase that Microsoft's Dev Tunnels SSH library grew from.

### .NET: Microsoft.DevTunnels.Ssh

- Client and server over any .NET `Stream`, with extensible channel requests [8].
- The README says it does **not** implement "connecting to a shell", "invoking shell commands"
  or "rendering a terminal". These "could be built on top" [8].
- Only `exec`, `shell`, `pty-req`, `signal`, `exit-signal` and `exit-status` are named
  request types. There is no `window-change` constant [10].
- No Ed25519 [10]. Built for the Dev Tunnels product. TUI hosting is not its use case.
- Last NuGet release 2026-08-24. Commits continue (2026-11-20) [8][9].

### .NET: TUI

- **Terminal.Gui v2** is the only full .NET TUI framework of the two. It is mature (11k stars;
  original author Miguel de Icaza; maintained by tig and BDisp) and released often [13]. Its
  drivers (Windows, DotNet, ANSI) all target the process's console [14]. To serve it over SSH
  you would either:
  1. write a custom `IComponentFactory`/`IOutput`/`IInput` and register it through the public
     `DriverRegistry`, passing per-session streams in somehow (e.g. `AsyncLocal`). This is
     **untested and unverified**.
  2. or spawn **one child process per SSH session** on a real PTY (FxSsh already ships PTY
     plumbing) running a Terminal.Gui client that talks to the bot over IPC. This is robust,
     but heavier, and the "no system shell" property then depends on how we launch the child.
- **Spectre.Console** can bind each `IAnsiConsole` to SSH streams through `AnsiConsoleSettings`
  [17]. It suits a menu/prompt/status-table style UI. It is not a windowed app with focus
  handling and mouse support. Still 0.x.

## Prior art (other ecosystems, for reference)

- `charmbracelet/wish` (Go, MIT, ~5.6k stars, active) is the best-known "SSH app" framework.
  It is not a candidate stack, but its middleware model (auth → PTY → bubbletea TUI) is a
  useful design reference [19].

## Open points / not verified

- OpenSSH's default key type for `ssh-keygen` is Ed25519 (believed since OpenSSH 9.5). I could
  not fetch openssh.com from this environment, so this is **unverified**. If it holds, missing
  Ed25519 means most Users' default keys won't work on the .NET servers without a contribution
  or a fork.
- Rebex's licence, price and shell API were not checked.
- Parsing SSH input bytes into key events for ratatui was not checked (see above).
- Whether DevTunnels' `ChannelRequest` event surfaces `window-change` was not checked.

## Sources

1. https://github.com/Eugeny/russh (repo metadata, contributors)
2. https://crates.io/crates/russh (0.66.1, downloads) and GitHub releases
3. https://github.com/Eugeny/russh/blob/main/russh/examples/ratatui_app.rs ; `ratatui_shared_app.rs` ; `russh/src/server/mod.rs` (`Handler` trait)
4. https://github.com/Eugeny/russh/blob/main/russh/Cargo.toml
5. https://github.com/Aimeast/FxSsh (repo metadata, commits)
6. https://www.nuget.org/packages/FxSsh (registration API: 1.5.0, 2026-11-27, MIT)
7. https://github.com/Aimeast/FxSsh/blob/dev/README.md ; `FxSsh.IntegrationTests/Integration/AdvancedAuthIntegrationTests.cs` ; `FxSsh/Messages/WindowChangeMessage.cs` ; `FxSsh/Services/Pty/`
8. https://github.com/microsoft/dev-tunnels-ssh (README, commits)
9. https://www.nuget.org/packages/Microsoft.DevTunnels.Ssh (3.12.42, 2026-08-24, MIT)
10. `src/cs/Ssh/SshAlgorithms.cs`, `src/cs/Ssh/Messages/Connection/ChannelRequestTypes.cs`, `src/cs/Ssh/README.md` in microsoft/dev-tunnels-ssh
11. https://github.com/ratatui/ratatui (MIT, releases)
12. https://crates.io/crates/ratatui
13. https://github.com/tui-cs/Terminal.Gui (formerly gui-cs; MIT; releases v2.6.0)
14. Terminal.Gui `develop`: `Terminal.Gui/App/Application.cs` (`Create(ITimeProvider?)`), `App/ApplicationImpl.cs` (internal factory ctors), `Drivers/DriverRegistry.cs`, `Drivers/AnsiDriver/AnsiOutput.cs`, `Drivers/TerminalDevice.cs`, `docfx/docs/application.md`
15. Terminal.Gui `Drivers/SizeDetectionMode.cs`
16. https://github.com/spectreconsole/spectre.console (MIT; releases) and NuGet `Spectre.Console`
17. Spectre.Console `src/Spectre.Console/AnsiConsoleSettings.cs`
18. GitHub Advisory Database, `ecosystem=rust&affects=russh` (queried 2026-12-06)
19. https://github.com/charmbracelet/wish
