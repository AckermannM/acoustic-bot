# Third-party terms: operator responsibility, audio only into voice channels

acoustic-bot knowingly ships features that sit against third-party terms:
- downloading YouTube audio into the Library goes against YouTube's ToS;
- matching Spotify and Deezer metadata to YouTube audio goes against Spotify Policy §III.5 / Terms §IV.2.2.c and Deezer's terms III.4.

We accept this because acoustic-bot is **self-hosted and non-commercial**: there is no hosted service, no public instance, and nothing sold. Complying with those terms is **the operator's responsibility**, and the README and the web UI's About page say so.

In return, the project keeps its own hands clean and makes sure acoustic-bot never becomes a distribution tool. **Audio leaves acoustic-bot only into voice channels.**

Decided in "Third-party terms stance" (#17). Background: yt-dlp research (#7), metadata resolution research (#8).

## Rules

- **No User-facing path to audio files.** None of these exist:
  - a Track or Sound download;
  - in-browser playback or preview (an HTML audio player is a download in disguise);
  - audio endpoints in the Companion App API, which only triggers playback on an Instance;
  - an Icecast or web stream.

  The only way out is an Owner-run full backup/export on the Host's command line, for backups and leaving acoustic-bot.
- **Opaque store, no encryption of our own.** Blobs are named by their SHA-256, with no extension, and no titles or folders on disk; all metadata lives in the database. Operators who want protection for data at rest use disk or volume encryption and encrypted backups, which the deployment docs recommend.
- **YouTube cookies are off by default.** The residential egress is the primary fix for bot checks. When cookies are configured, the docs and the settings page say: throwaway account only, it can be banned. acoustic-bot never asks for a User's own Google login.
- **Spotify:**
  - The official API is used for Tracks, albums and own/collaborative playlists.
  - Reading public playlists via the embed page is an **opt-in Host setting**, off by default, labelled unofficial and liable to break.
  - Only metadata is ever read from Spotify, never audio.
- **Deezer:** only the keyless public API, for metadata (tracklists, ISRCs).
- **Repository hygiene:**
  - no bundled cookies or tokens;
  - nothing that defeats DRM;
  - cookie and PO-token setup docs link to yt-dlp's own wiki instead of rehosting workarounds.

## Considered Options

- **Stream-only, no Spotify:** stays closer to the terms but guts the brief, since the Library is the point of the bot.
- **Encrypting the Library at rest:** decryption is cheap (about 1 GB/s against roughly 20 KB/s of playback), but it can't stop the one party it would target, the operator:
  - acoustic-bot is open source, so an admin can add their own download button;
  - the running bot must hold the key, so root on the Host can read it;
  - the audio is publicly fetchable with yt-dlp anyway.

  It would add a "lost key = lost Library" failure mode for no real gain. Rejected in favour of the opaque store.
- **Calling the encryption a "digital lock":** §95a UrhG protects technical measures that *rightsholders* apply to their works. An operator's own encryption of music they don't own almost certainly doesn't qualify. We make no such claim. (Not legal advice.)
- **A Track-download Permission (Admin only):** first planned in "v1 feature list and phase order" (#14) and dropped here; it is a distribution path we don't need.

## Consequences

- The operator is not technically restricted: on their own hardware with open source, that is impossible. An operator who modifies acoustic-bot to hand out files is the one distributing them, and the one responsible for it.
- No pre-listening in the browser: a Sound or Track is heard by playing it through an Instance.
- Spotify public-playlist links work only where the operator opts in, and they may break without notice.
- The Library has no download or browser-playback routes to secure or audit.
