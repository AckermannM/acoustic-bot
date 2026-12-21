# Changelog

All notable changes to acoustic-bot: the Host, the Egress and the Stream Deck plugin, which share one version. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/): every 0.x release is a beta, `X.Y.Z-beta.N`. How a release is made: [docs/releasing.md](https://github.com/AckermannM/acoustic-bot/blob/main/docs/releasing.md).

## [Unreleased]

### Added

- **Play and Queue show why a link is slow, with Cancel.** On the Queue page, Play and Queue open a dialog naming the link's current phase (waiting for one of your Egresses to come online, reading the link, fetching an item) until it plays, fails or is cancelled.
- **Playlists are confirmed before they are queued.** On the Queue page, Play, Queue and Play & save on a playlist link show its name, how many items it has and how many will be queued, and queue nothing until you continue. A single video plays at once, as before. Chat commands need no confirmation.
- **API: playlist offers.** `POST /instances/{id}/streams` and `POST /instances/{id}/downloads` answer a playlist link with `{"offer": {job, kind, link, playlist, items, count}}` and queue nothing. `POST /instances/{id}/streams/{job}/confirm` and `POST /instances/{id}/downloads/{job}/confirm` (body `{"queue": bool}`, same Permissions and Feature switch as the request) carry the job on and answer as the request would have; only whoever started the job may confirm it. Within 5 minutes the playlist isn't read again; after that it is, however late the confirmation comes. Cancelling with `POST /link-jobs/{id}/cancel` drops an offer. Link job events gain the `offered` phase and `count`.
- **API: Link jobs.** The events stream sends a `linkJob` event, only to the User who started the job, for every phase it enters (`starting`, `waiting-for-egress`, `reading`, `fetching`, `saving`, then `done`, `failed` or `cancelled`). `POST /api/v1/link-jobs/{id}/cancel` cancels a job, for whoever started it or an Owner; Companion Apps are refused. A Streams or Play & save request whose job is cancelled answers `409` with the code `link-job-cancelled`.

### Changed

- **Link commands in chat say why they are slow.** `!ytstream`, `!qytstream`, `!yt` and `!qyt` stay silent when they answer within 5 seconds. After that, instead of "Fetching ‹link› …", they post one message the first time they wait for one of the sender's Egresses to come online (naming it), read a playlist (with its name and item count) or fetch an item, and then the answer as before.
- **Cancelling a link stops its download.** When a Stream link is no longer waited for (such as a closed Queue page), yt-dlp stops and the Egress is released, unless the Stream is also about to play.
- **Playlist saves run in the background.** Once Play & save on a playlist is confirmed (or `!yt`/`!qyt` is sent), all its items go into the Queue at once, in order, as pending items, playing now or queued as asked, and the Library Playlist is made right away. Items are saved one at a time in playlist order; each becomes its Track in the Queue and joins the Playlist as it is saved, so the first plays without waiting for the rest. A pending item that comes up shows as buffering ("Downloading ‹Title› …"). One that fails leaves the Queue and is counted in the summary. The web shows a persistent "Saving ‹Name›: 12 of 87" toast with Cancel, then the summary; chat posts at most one progress line each quarter, then the summary. Cancel, or switching downloading links off, stops the save at once (yt-dlp stops and its Egress is released) and removes the remaining pending items; what was saved stays. A save stopped by the switch says why, on the web and in chat. Removing a pending item from the Queue by hand doesn't stop it from being saved. Nothing resumes after a restart: Refresh, or saving the playlist link again, fills in what is missing.
- **A playlist already in the Library is saved like a new one.** Play & save, `!yt` and `!qyt` on a playlist link whose Playlist is in the Library offer it (on the web), queue its items as pending items and save in the background like a new playlist, and count as the User's one save; the save adds to the Playlist only the items it misses, without duplicating Tracks.
- **The pending item about to play downloads first.** When the Queue reaches a pending item out of playlist order (a skip, a reorder, or the item before it ending early), its save downloads it next; a pending item that comes up next in the Queue is saved ahead, right after the one that plays, as the next Stream is fetched ahead.
- **One playlist save per User at a time.** A second playlist save by the same User is refused with "You're already saving ‹Name› (12 of 87); cancel it or wait."; on the web, its offer stays open to be confirmed later. Other Users' saves run alongside, each through their own Egress. In `/api/v1`, confirming such a save answers `409` with the code `already-saving`.
- **`/api/v1`:** `POST /instances/{id}/downloads/{job}/confirm` answers `202` at once with `{"job": …}` instead of waiting for every item. Queue items and `status.playing` gain `pending` (the save's Link job ID) on pending items. `linkJob` events of a save gain `failed`, `stopped` and `reason` beside `saved` and `total`; `reason` is set whenever switching downloading links off stopped the save.
- **The Streams cap follows the Host setting.** A playlist link plays as many Streams as the Host's playlist link setting allows (default 100), as saves already did.
- **`/api/v1`:** `POST /instances/{id}/streams` and `POST /instances/{id}/downloads` answer with `playlistLink`, the playlist's own link as yt-dlp reported it, when the link named a video and a playlist and only the video played or was saved. Both take an optional `skip`, a link to a video handled already: a playlist's item of that video (matched by video ID) is left out of the offer's `count` and of what is queued, and the offer gains `skipped`; a save still adds it to the Library Playlist, without downloading it again.

### Fixed

- **Audio plays on Hosts with FFmpeg 7.1.** On a Host running outside the image with FFmpeg 7.1 (such as Debian 13's), nothing was ever heard: FFmpeg waited for up to 26 seconds of audio before encoding any, and the bot never sends it that much ahead. The image's FFmpeg wasn't affected.
- **YouTube downloads no longer fail now and then with `HTTP Error 403: Forbidden`.** yt-dlp couldn't solve YouTube's JavaScript challenges, so YouTube refused some formats. The image now has Deno and yt-dlp's challenge solver scripts (`yt-dlp-ejs`, pinned with yt-dlp), and each yt-dlp update installs the solver scripts that version names. An update whose yt-dlp can't solve the challenges fails its check and is rolled back, and the yt-dlp card says why.
- **A Host whose yt-dlp can't solve YouTube's challenges repairs itself.** If the yt-dlp in use has no JavaScript runtime or no solver scripts matching its version, such as one updated to before updates installed the scripts, the next update reinstalls it even with no newer version out, once it passes the check. Until then the Health card lists it as a Host problem, linked to the yt-dlp card, while streaming or downloading links is on.
- **A link with a video and a list plays only the video.** A YouTube link opened from a Mix or from inside a playlist (`watch?v=…&list=…`) no longer queues or saves the whole list, with Play, Queue, Play & save, `!ytstream`, `!qytstream`, `!yt` and `!qyt` alike. The answer says it was part of a playlist and gives the playlist's own link to queue all of it. On the Queue page, the dialog then asks "‹Title› is part of a playlist. Queue the rest of it?" (Save after Play & save); Queue playlist (or Save playlist) carries on in the same dialog with the playlist's offer, leaving out the video that already played, which a save still adds to the Library Playlist. A playlist still expands from a playlist link.
- **A Mix never expands.** A Mix link without a video is refused with a reason, and no Library Playlist is made from a Mix. YouTube Music's curated playlists (`list=RDCLAK5uy_…`) aren't Mixes and expand like any playlist.
- **A Stream whose audio isn't fetched yet shows as buffering, not as playing silence.** The player bar shows a spinner with "Fetching ‹Title› …" or "Waiting for Egress ‹Name› …", and the position holds still until the audio starts. When an Instance shows now playing in its description, the description says the same meanwhile; nothing is posted to chat. In `/api/v1`, an Instance's `status` gains `buffering` (`null`, or `{reason, egress}` with reason `fetching`, `downloading` or `waiting-for-egress`).

## [0.1.0-beta.1] - 2026-12-09

The first beta: Phase 1 (Core) and Phase 2 (Soundboard) of the [v1 PRD](https://github.com/AckermannM/acoustic-bot/blob/main/docs/prd/v1.md). It replaces our SinusBot.

**What this beta promises:**

- **Your data is kept from here on.** Database migrations only go forward, and a Host started on this beta keeps its data through every later release. An older Host refuses a newer database, so to roll back, restore the backup you took before upgrading ([docs/deployment.md](https://github.com/AckermannM/acoustic-bot/blob/main/docs/deployment.md#upgrading-and-rolling-back)).
- **`/api/v1` and the Companion App contract may still change before 1.0.** The release notes call out every change.
- **Run the same version on the Host and its Egresses.**

### Added

- **Hosting.** One Docker image for the Host, `ghcr.io/ackermannm/acoustic-bot`, for linux/amd64 and linux/arm64, with the web UI, an LGPL build of FFmpeg and yt-dlp. The first person to open the web UI becomes the Owner. A Compose example for Traefik.
- **Instances.** Many Instances per Host, each on its own TeamSpeak 3 Voice server with its own Queue and playback: ducking while people talk, Alone mode, Follow me, Remember channel, returning after a kick, and `!join`.
- **Library.** Tracks in Folders, uploads, Playlists and Stations (live radio links, never cached; `!stream`). Saving links to the Library with yt-dlp: `!yt` and `!qyt`, Play & save, playlist links with Refresh, and saving the Stream that plays.
- **Streams.** Playing links without saving them: `!ytstream`, `!qytstream` and **Play**, with a Stream cache (7 days, 5 GB).
- **SinusBot import.** `acoustic-bot import sinusbot` brings in the Library, Playlists, Stations and SFX Tracks as Sounds, with a read-only `--check` and a report.
- **Egresses.** `acoustic-bot-egress`, a residential Egress that pairs with the Host and carries its yt-dlp traffic out over one outgoing WebSocket tunnel. It refuses private addresses, allows only listed domains, and can be shared, with quotas, a usage log and pause. Image `ghcr.io/ackermannm/acoustic-bot-egress`, or a standalone binary attached to the release.
- **yt-dlp updates.** A daily update with a smoke test, through an Egress if there is one, and rollback.
- **Accounts.** Users, Roles and Grants (Host-wide or per Instance, for Users, TeamSpeak server groups and Guests), Voice identity linking, invites, SMTP, email confirmation and password reset by link, `!reset` or email.
- **Activity log** of changes to the Library, Queue, Roles, Grants and Owners, Feature switches, Sounds, Egresses, Companion Apps and sign-ins.
- **Feature switches** for password reset by email, Egresses, streaming links, downloading links, the soundboard and Companion Apps, each forced on or off by an `ACOUSTIC_BOT_<FEATURE>_ENABLED` variable if you like. Host problems show on the Health card.
- **Owner export.** `acoustic-bot export` writes every Track and Sound as an ordinary audio file, a manifest and a copy of the database without secrets.
- **Soundboard.** Sounds play over the music on an Instance, ducking it, and never enter a Queue. Upload, edit and delete them on the Sounds page; a cooldown per User; "Where I am" finds the Instance in your channel. A Sound plays only on an Instance whose channel holds one of your Voice identities.
- **Companion Apps.** Personal tokens and pairing by code, each Companion App grant cut down to its Scopes and Instances, listed and revoked under **My apps**. Apps get live events over a WebSocket. Refusals carry a machine-readable `code`. See [docs/companion-app-api.md](https://github.com/AckermannM/acoustic-bot/blob/main/docs/companion-app-api.md).
- **Stream Deck plugin** (MIT), for Elgato's Stream Deck app and OpenDeck: Play Sound, Stop Sounds, Skip, Pause/Resume, Volume +, Volume − and Now playing, each acting where you are or on a pinned Instance. The `.streamDeckPlugin` is attached to the release.

### Known gaps

- The Stream Deck plugin asks the Host where you are every 15 seconds, because no event announces a User changing channel.
- Pending pairing codes and the Sound cooldown are kept in memory: a restart of the Host expires them.
