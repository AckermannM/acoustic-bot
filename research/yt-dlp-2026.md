# yt-dlp in 2026: proxying, PO tokens, updates

> Research for ticket #7. Written 2026-12-06. Throwaway branch, never merged.
>
> **Question:** How should acoustic-bot drive yt-dlp reliably from a datacenter Host in 2026?
> Cover Mendil's residential-proxy setup, PO tokens / cookies / bot-detection workarounds, the
> yt-dlp options that matter for audio-only downloads into a Library, and how to keep yt-dlp
> current (brief §6 Q8).
>
> Sources were read on 2026-12-06 at these revisions:
> - yt-dlp release `2026.12.06` (latest stable), README at `master` `2dac3f3`
> - yt-dlp wiki pages [PO-Token-Guide], [Extractors#youtube], [EJS] (wiki has no pinned revision)
> - Mendil `main` `a4b0c94` ([ulaski/mendil])
> - bgutil-ytdlp-pot-provider `master` `26475e9`, release `2.0.2` ([bgutil])
>
> Claims marked **(unverified)** are inference or memory, not backed by a primary source read here.

## TL;DR

1. **Two independent problems.** (a) YouTube's *IP reputation* check ("Sign in to confirm you're
   not a bot", HTTP 429) hits datacenter IPs; it is fixed by **cookies of a throwaway account** or
   a **residential proxy**, not by updating. (b) *Extraction breakage* (nsig, "Unable to extract",
   403 on formats) is fixed by **a current yt-dlp + EJS + a JS runtime**, sometimes a **PO token
   provider**. Design for both.
2. **Mendil's "residential proxy setup" is just `--proxy`.** One env var `YTDLP_PROXY` is passed to
   every yt-dlp call; it carries only yt-dlp traffic, not TeamSpeak. There is no rotation, pool,
   fallback or proxy-only-on-failure logic. Cookies (`YTDLP_COOKIES_FILE`) are its Fix 1;
   PO tokens are "not built in yet".
3. **PO tokens are a mitigation, not a fix for datacenter IPs.** bgutil's own README: a PO token
   "does not bypass IP-based login restrictions"; on datacenter IPs you additionally need cookies.
4. **Recommended stack (if the evidence holds on our Host):** yt-dlp via pip in a venv as
   `yt-dlp[default]` (pulls `yt-dlp-ejs`), Deno or Node ≥ 22 as JS runtime, ffmpeg; optional
   cookies file and optional proxy as config; optional bgutil HTTP provider sidecar. Pin yt-dlp in
   the image **and** let the bot upgrade the venv at runtime with smoke test + rollback (Mendil's
   pattern). Rebuild the image regularly so the pinned baseline doesn't drift far.
5. **First thing to do on the real Host:** test whether it is blocked at all. Mendil's docs say
   "Many servers never see it" and it "depends on your provider and changes over time".

## 1. Why datacenter hosts get blocked

- Mendil's guide: YouTube "treats traffic from data-center IP ranges (VPS and cloud providers)
  with suspicion and often asks those IPs to sign in. Home connections are rarely affected …
  Many servers never see it." It also states that an update does **not** fix this error.
  ([Mendil YouTube guide])
- yt-dlp wiki rate limits (default settings): guest sessions ~300 videos/hour (~1000
  webpage/player requests/hour); accounts ~2000 videos/hour. Exceeding it gives "This content
  isn't available, try again later"; recommended remedy is a 5-10 s delay between downloads
  (`-t sleep` or the sleep options). ([Extractors#youtube])
- No yt-dlp maintainer statement explaining the datacenter block mechanism was found; the
  explanation above is Mendil's. **(mechanism unverified)**

## 2. Mendil's proxy and cookie setup (how it works)

Docs: `site/src/content/docs/guides/youtube.md` ([Mendil YouTube guide]); code:
`src/ytdlp.js`, `src/config.js`, `src/prefetch.js`.

- **Detection.** `src/ytdlp.js` classifies yt-dlp stderr matching `confirm you.?re not a bot`,
  `sign in to confirm`, `HTTP Error 429` as a *YouTube block* and a *global error*: playback halts
  immediately (queue is kept) instead of failing every track, and the chat links the guide.
- **Fix 1, cookies.** Throwaway Google account, export in a private window with a cookies.txt
  extension, close the window immediately (YouTube rotates cookies of open sessions). Mount as
  `./cookies:/cookies`, **writable** by the container user (uid 1000) "because yt-dlp saves
  refreshed cookies back to it"; set `YTDLP_COOKIES_FILE=/cookies/cookies.txt`. Cookies expire
  after weeks or months and must be re-exported. This matches the yt-dlp wiki's export procedure
  (private window, navigate to `youtube.com/robots.txt`, export, close) and its warning that the
  account may be banned and to use a throwaway account. ([Extractors#youtube])
- **Fix 2, proxy.** `YTDLP_PROXY=socks5://user:password@proxy.example.com:1080` (`http://`,
  `https://`, `socks5://` work). In code, `baseArgs()` simply appends `--proxy <url>` to **every**
  yt-dlp invocation (search, resolve, prefetch download, updater smoke test). "Only YouTube
  traffic (yt-dlp) goes through the proxy. The TeamSpeak connection does not." No rotation,
  health check or conditional use.
- **Fix 3, PO tokens.** Points to the yt-dlp PO Token Guide; "Mendil doesn't bundle a provider
  yet, but it is on the roadmap."
- Mendil has no issues on proxies or PO tokens in its tracker (searched 2026-12-06).

Implications for us:
- `--proxy` routes **all** yt-dlp HTTP, including the media download itself, so a residential
  proxy billed per GB pays for every downloaded track. yt-dlp has no "proxy only the API calls"
  option in its README's network section. Splitting would also likely fail because googlevideo
  media URLs are bound to the requesting IP. **(IP binding unverified)**
- Because we download into a Library once (not stream every play), proxy bandwidth is
  proportional to new tracks only — far cheaper than Mendil's per-play use.

## 3. PO tokens, JS challenges and clients

From [PO-Token-Guide], [EJS] and the yt-dlp 2026.12.06 source:

- **PO (Proof of Origin) token**: attestation from BotGuard (web) / DroidGuard / iOSGuard. Without
  it, affected clients' format URLs may return 403, "or result in your account or IP address
  being blocked". Most are bound to the video ID, so one token per video; lifespan possibly ~12 h.
  Manual extraction is no longer recommended; use a provider plugin.
- **Enforcement table** (wiki): `web` needs PO for Subs+GVS; `mweb`, `web_music`, `tv_simply`
  need it for GVS; `tv`, `android_vr`, `web_embedded` don't (with caveats: `tv` is DRM-only
  without cookies). GVS PO isn't required for Premium.
- **Defaults in the code differ from the wiki table.** yt-dlp 2026.12.06
  `yt_dlp/extractor/youtube/_video.py`: `_DEFAULT_CLIENTS = ('tv_samsung', 'visionos')`,
  `_DEFAULT_AUTHED_CLIENTS = ('tv_downgraded', 'web')`. So *with cookies* yt-dlp switches to a
  client set that includes `web`, which the wiki lists as needing PO tokens for GVS. Whether
  `tv_downgraded` covers audio-only without a PO token was not checked. **(unverified)** — the
  practical consequence is that "cookies + PO provider" is the combination to test.
- **Providers.** The wiki features `bgutil-ytdlp-pot-provider` (Brainicism, "maintained by a yt-dlp
  maintainer") and `yt-dlp-getpot-wpc` (coletdjnz, browser-based fallback).
  - bgutil = Python plugin + HTTP server (Docker image `brainicism/bgutil-ytdlp-pot-provider`,
    port 4416, Node or Deno flavour). Plugin is found by yt-dlp automatically at
    `http://127.0.0.1:4416`, else `--extractor-args "youtubepot-bgutilhttp:base_url=…"`.
  - Server is **unauthenticated**; README warns to publish only on loopback (in our compose: an
    internal network, no published port).
  - The plugin forwards yt-dlp's `--proxy` and `--source-address` to the server
    (`plugin/yt_dlp_plugins/extractor/getpot_bgutil_http.py`, `'proxy': request.request_proxy`),
    so attestation goes out via the same IP as the download.
  - README caution: a PO token "does not guarantee bypassing 403 errors or bot checks" and "does
    not bypass IP-based login restrictions … (common on datacenter IPs), you additionally need to
    pass cookies". Requires yt-dlp ≥ 2025.05.22. GPL-3.0.
- **EJS (JS challenge solving) is mandatory for YouTube.** yt-dlp needs `yt-dlp-ejs` plus an
  external JS runtime: Deno ≥ 2.3.0 (default, recommended, sandboxed), Node ≥ 22 (needs
  `--js-runtimes node`), QuickJS, Bun (deprecated). pip installs get `yt-dlp-ejs` via
  `yt-dlp[default]`; it "SHOULD be updated alongside yt-dlp" and old versions are ignored.
  Official binaries bundle it. ([EJS], README "DEPENDENCIES")
- Mendil uses `--js-runtimes node` because Node is already in its image.

## 4. yt-dlp options for audio-only downloads into a Library

Option texts from the yt-dlp README (master `2dac3f3`); the choice is ours.

| Purpose | Option(s) | Note |
|---|---|---|
| Pick audio | `-f 'bestaudio/best'` (Mendil: `bestaudio[ext=webm]/bestaudio/best`) | YouTube audio is Opus in WebM or AAC in M4A |
| Audio-only file | `-x` (`--extract-audio`), `--audio-format best` (default) | With `best`, ffmpeg **stream-copies** a common audio codec (no re-encode); verified in `postprocessor/ffmpeg.py` `FFmpegExtractAudioPP`. Needs ffmpeg + ffprobe |
| Avoid lossy re-encode | don't force `--audio-format mp3` / `-t mp3` | Re-encoding Opus → MP3 loses quality; `--audio-quality` default 5 |
| Metadata | `--embed-metadata`, `--embed-thumbnail`, `--write-info-json`, `--print after_move:filepath` | Info JSON / `--print` gives the Library importer structured data instead of parsing filenames |
| Dedup | `--download-archive FILE` | Records IDs; skips already-downloaded videos |
| Single item | `--no-playlist`, `--` before the URL | Mendil uses `--` so a URL can't be read as an option |
| Limits | `--max-filesize`, `--socket-timeout` | Mendil: 200M, 10 s |
| Rate limit hygiene | `-t sleep` (= `--sleep-subtitles 5 --sleep-requests 0.75 --sleep-interval 10 --max-sleep-interval 20`) | Wiki recommends 5-10 s between downloads |
| Bot-check workarounds | `--cookies FILE`, `--proxy URL`, `--extractor-args youtube:player_client=…` | See §2-3 |
| JS runtime | `--js-runtimes node` (or default Deno) | §3 |
| Reproducibility | `--ignore-config` or `--config-locations` | Keeps a host-level yt-dlp config from leaking in **(our suggestion)** |
| Impersonation | `--impersonate` with `curl_cffi` (`yt-dlp[default,curl-cffi]`) | README: needed for some sites with TLS fingerprinting; not shown to matter for YouTube **(unverified)** |

## 5. Keeping yt-dlp current (brief §6 Q8)

- **Cadence.** README: `stable` is released "(mostly) monthly" and "is often 'stale' and prone to
  external breakage"; **`nightly` is "the recommended channel for regular users"**, available as
  PyPI pre-releases (`pip install -U --pre "yt-dlp[default]"`). Recent stables: 2026.08.19,
  10.21, 10.26, 11.23, 12.06 (GitHub releases). Versions > 90 days old print an update warning.
- **Self-update mechanics.** `yt-dlp -U` / `--update-to CHANNEL@TAG` works only for release
  binaries; pip installs update by re-running pip. A pip install also needs `yt-dlp-ejs` updated
  in lockstep, which `pip install -U "yt-dlp[default]"` does.
- **Mendil's approach** (`src/ytdlp-update.js`, `Dockerfile`, `docker/requirements.txt`):
  - Image pins `yt-dlp[default]==2026.11.23` in a venv at `/opt/yt-dlp`, **owned by the runtime
    user** so it can be upgraded in place; Dependabot proposes pin bumps.
  - At runtime: first check 2 min after start, then daily, plus on failures matching
    "outdated" hints (`Unable to extract`, `nsig extraction failed`, `Signature extraction failed`,
    `Precondition check failed`, `Requested format is not available`, `Please report this issue`),
    rate-limited to once per 6 h. Never on bot-check errors.
  - Upgrade via `pip install --upgrade yt-dlp[default]` (stable channel), then a **smoke test**
    (`--simulate` on a recently working URL); on failure **rollback** with
    `pip install yt-dlp[default]==<previous>`. Standalone-binary mode uses
    `--update-to stable` and keeps a `.previous` copy.
  - Toggle `YTDLP_AUTO_UPDATE` (default on). Updates are lost on container recreate, then redone
    within minutes.
- **Trade-offs.**
  - *Image rebuild only*: reproducible, but a YouTube change breaks downloads until someone
    rebuilds and redeploys; stable alone can be "stale".
  - *Runtime self-update*: fast recovery, but the running code differs from the image, the
    venv must be writable (wider attack surface: a compromised PyPI release runs immediately),
    and behaviour is less reproducible.
  - *Hybrid (Mendil)*: pinned baseline + runtime upgrade with smoke test and rollback.
- **Recommendation:** hybrid. Pin in the image and rebuild on a schedule (CI/Renovate/Dependabot),
  plus a runtime updater that is (a) triggered by extraction-failure patterns and a daily timer,
  (b) smoke-tested with rollback, (c) logs the active version, (d) can be disabled. Consider the
  `nightly` channel for the runtime updater given the README's own advice — but that is a
  reliability vs. supply-chain-risk call for an ADR. **(policy choice, not a sourced fact)**

## 6. Recommendation for acoustic-bot

1. Package yt-dlp as a pip venv `yt-dlp[default]` (+ `bgutil-ytdlp-pot-provider` plugin if we go
   that way) with Deno or Node ≥ 22 and ffmpeg/ffprobe in the image.
2. Wrap yt-dlp behind one module that builds the argument list (cookies, proxy, JS runtime,
   `--`), classifies errors into *blocked* / *outdated* / *per-track*, and reports the yt-dlp
   version — the Mendil split is a good template.
3. Make **cookies file** and **proxy URL** optional config, unset by default. Mount cookies
   writable. Document the throwaway-account rule.
4. Treat the bgutil HTTP provider as an optional sidecar on an internal Docker network; turn it
   on only if testing shows 403s/missing formats.
5. Library downloads: `-f bestaudio/best -x --audio-format best --embed-metadata
   --write-info-json --download-archive … --no-playlist -t sleep`, then hand file + info JSON to
   the Library.
6. Hybrid update strategy as in §5.

## 7. Caveats and gaps

- Nothing here was tested on our Host. Whether its IP range is flagged is the decisive unknown.
- YouTube changes enforcement continually; the wiki says PO token knowledge "is subject to
  change". The wiki's client table already disagrees with the code's defaults.
- Residential proxy *providers* (pricing, per-GB billing, ethics of how their IP pools are
  sourced) were not researched.
- Downloading from YouTube is against YouTube's Terms of Service; cookies from an account risk a
  ban (yt-dlp wiki). Not legal advice; fits brief §4 as a separate question.
- `yt-dlp-getpot-wpc` (browser-based provider) was not examined.
- There is no `GLOSSARY.md` in the repo yet; terms (Host, Library) were taken from the ticket.

[PO-Token-Guide]: https://github.com/yt-dlp/yt-dlp/wiki/PO-Token-Guide
[Extractors#youtube]: https://github.com/yt-dlp/yt-dlp/wiki/Extractors#youtube
[EJS]: https://github.com/yt-dlp/yt-dlp/wiki/EJS
[ulaski/mendil]: https://github.com/ulaski/mendil/tree/a4b0c94df02f3f0f1a846dfbc7885439a0308ef2
[Mendil YouTube guide]: https://github.com/ulaski/mendil/blob/a4b0c94df02f3f0f1a846dfbc7885439a0308ef2/site/src/content/docs/guides/youtube.md
[bgutil]: https://github.com/Brainicism/bgutil-ytdlp-pot-provider/tree/26475e9d3665b972c4aeb83b4dbaafcf64b88438

Other sources:
- yt-dlp README: https://github.com/yt-dlp/yt-dlp/blob/2dac3f3f757706cf711f5dd8cef4ef8a8d845575/README.md
- yt-dlp default clients: https://github.com/yt-dlp/yt-dlp/blob/2026.12.06/yt_dlp/extractor/youtube/_video.py#L144-L148
- yt-dlp ExtractAudio: https://github.com/yt-dlp/yt-dlp/blob/master/yt_dlp/postprocessor/ffmpeg.py
- Mendil code: [`src/ytdlp.js`](https://github.com/ulaski/mendil/blob/a4b0c94df02f3f0f1a846dfbc7885439a0308ef2/src/ytdlp.js), [`src/ytdlp-update.js`](https://github.com/ulaski/mendil/blob/a4b0c94df02f3f0f1a846dfbc7885439a0308ef2/src/ytdlp-update.js), [`Dockerfile`](https://github.com/ulaski/mendil/blob/a4b0c94df02f3f0f1a846dfbc7885439a0308ef2/Dockerfile), [`docker/requirements.txt`](https://github.com/ulaski/mendil/blob/a4b0c94df02f3f0f1a846dfbc7885439a0308ef2/docker/requirements.txt)
- bgutil plugin proxy forwarding: https://github.com/Brainicism/bgutil-ytdlp-pot-provider/blob/26475e9d3665b972c4aeb83b4dbaafcf64b88438/plugin/yt_dlp_plugins/extractor/getpot_bgutil_http.py#L130
