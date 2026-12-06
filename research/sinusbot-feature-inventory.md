# SinusBot feature inventory

> Research for ticket #6. Written 2026-12-06. Functionality only, described in our own words.
> No SinusBot binary code was read or decompiled (brief §4). Sources are the archived `SinusBot`
> GitHub org repos, the public scripting docs, and the plain-JS scripts and README shipped in the
> local 1.1f package. Items marked **(unverified)** could not be confirmed from a first-party source.

## Answer in one paragraph

SinusBot is one **Host** process running several **Instances**, each a TS3 (or Discord) client
with its own nickname, server, channel, **Queue** and playback state. Every Instance shares one
**Library** of uploaded files, URL entries (streams and radio) and folders, plus **Playlists**.
Access works through **Users** with a 32-bit privilege bitmask (14 flags documented first-party),
optionally overridden per Instance. A User can be bound to a TS identity, TS server group or
Discord role, so chat commands are authorised the same way. Almost all user-visible behaviour
beyond playback (chat commands, alone mode, follow-me, welcome, ads, ...) is implemented as
**bundled JavaScript scripts** on a documented scripting API. We can therefore replicate it from
documentation without touching the binary. The biggest gap: the official HTTP API reference
(`sinusbot.com/api`, an apiDoc site) is **not recoverable**. The Wayback Machine has only the
empty template, not its `api_data.js`. The HTTP inventory below comes from the first-party PHP
wrapper instead and is therefore incomplete.

## Sources

| Id | Source | Trust |
|---|---|---|
| S1 | `SinusBot/docs` repo (archived; source of sinusbot.github.io/docs): `docs/*.md` | first-party |
| S2 | `SinusBot/scripting-docs` repo (archived; source of sinusbot.github.io/scripting-docs): `api/*.js` | first-party |
| S3 | `SinusBot/scripts` repo, `default-attached/*.js` (archived) | first-party, MIT/plain JS |
| S4 | Local `sinusbot-1.1f-amd64/scripts/*.js` + `README.md`. The 8 default scripts are **byte-identical** to S3. `command.js` (MIT, David Kartnaller) is extra | first-party package, source of download unverified |
| S5 | `SinusBot/api-php` repo (archived, GPL-2.0), the official PHP wrapper of the HTTP API | first-party |
| S6 | `07artem132/whmcs-SinusBot-docker-provider` `SinusBot.php`: example API responses | **third-party**, used only to fill gaps and marked as such |
| S7 | Wayback CDX for `sinusbot.com/api/*`: only the HTML shell and vendor assets were captured, not the API data | used to confirm the gap |

## Vocabulary mapping (GLOSSARY.md vs SinusBot)

| Our term | SinusBot term | Notes |
|---|---|---|
| Host | "the bot", "SinusBot", installation | One process, `config.ini`, data dir |
| Instance | Instance (also "bot" in `botId` / `/bot/...` paths) | Same concept. Backend `ts3` or `discord` |
| Voice server | TeamSpeak server / Discord guild ("server" in settings: `serverHost`, `serverPort`) | |
| Library | "Files", "Music", the store | Holds files, URL entries **and folders** |
| Track | "file" / "track" (`type`: empty = file, `url`, `folder`) | A folder is a Library entry in SinusBot; we would not call it a Track |
| Playlist | Playlist | Can be "imported" from a URL (e.g. a YouTube playlist) |
| Queue | Queue | Per Instance. A Playlist is separate and can be "active" alongside it |
| User | User / "bot user account" | Has **privileges** (we say permissions) |
| Companion App | (none) | Closest: HTTP API with a User login. The hosting edition had "automatic logins" (S1 faq/general) |
| Sound | (none) | No soundboard. Closest: TTS `say` / `playAsNext` |

## 1. Instances and Instance settings

**Instance lifecycle** (S5 `Instance.php`, `API.php`):
- List, create (nickname + backend `ts3`|`discord`), delete.
- `spawn` (connect), `respawn` (reconnect), `kill` (disconnect); `status`, per-Instance `log`.
- Channel list of the Voice server; avatar upload/delete.
- A "default bot" id (`/botId`) used at login.
- Instance count: 2 by default on old versions, more with a free licence. Licensing was removed
  in 1.0.1 / 1.0.2 for Linux (S1 licenses.md, faq/features.md).

**Instance settings**. First-party evidence comes from the scripting API, which exposes them
(S2 `engine.js`, `audio.js`, `media.js`):
- nickname; default channel; command prefix
- chat-command sources to ignore: server chat, channel chat, private chat (three checkboxes)
- transmit mode: channel (default) or **subscription mode** (only subscribed clients/channels hear the bot)
- user self-registration via chat on/off
- avatar: from current track's thumbnail, from a URL, from a server banner, default, none
- TTS URL (external service, placeholders `__TEXT` / `__LOCALE`) and TTS default locale (S1 tts.md)
- **idle track** (plays when nothing else does) and **startup track**
- volume, repeat, shuffle, mute; instance and bot log level

Additional settings fields seen in an example `GET /bot/i/{id}/settings` response
(**S6, third-party, unverified**): `name`, `mode`, `serverHost`, `serverPort`, `serverPassword`,
`channelName`, `channelPassword`, `updateDescription` (write the current track into the client
description), `announce` + `announceString` (announce track in chat), `identity` +
`identityLevel` (TS identity and its security level), `enableDucking` + `duckingVolume`
(lower the volume while others talk), `channelCommander`, `stickToChannel`, `ignoreChat*`,
`idleTrack`, `startupTrack`, `script`.

**Host-level config** (`config.ini`, S1 configuration.md). These are relevant to features:
`ExternalFileBase` (index an existing music directory, see §3), `UploadLimit` (default 80 MiB),
`MaxBulkOperations` (300), `InstanceActionLimit` (6 actions/s per Instance), `EnableWebStream`
(export audio via HTTP/Icecast), `YoutubeDLPath` + `[YoutubeDL]` download tuning, TTS modules,
`[SpeechRecognition]`, scripts `AllowReload`/`DevMode`, TS avatar limits, `IsProxied`, SSL.

## 2. User and permission model

**Users** (S5 `User.php`, S2 `User.js`, S1 faq):
- Username + password for the web UI and HTTP API (`POST /bot/login` with `botId`).
- A User can be **bound** to a TS/Discord unique ID (`tsuid`), to a TS server group ID (`tsgid`;
  `-1` = everyone, which is how guests get chat-command rights) or, since 1.0, to a Discord role.
  Chat commands are authorised through these bindings.
- **Global privileges** plus **per-Instance privileges** (`instancePrivileges`, since
  1.0.0-beta.9). The default commands check `global | instance` (S3 `sinusbot-commands.js`).
- Chat `!register <name>` creates a User bound to the caller, with no privileges. It can be
  switched on or off per Instance.
- `isAdmin` field and the all-bits value `2147483647` appear in example responses (**S6, unverified**).

**Privilege flags** (bitmask). The first-party names come from S2 `User.js` and S3:

| Bit | Value | First-party name (S2/S3) | Third-party name (S6) |
|---|---|---|---|
| 0 | 1 | Login | PRIV_LOGIN |
| 1 | 2 | **(unverified)** | PRIV_LIST_FILE |
| 2 | 4 | Upload Files | PRIV_UPLOAD_FILE |
| 3 | 8 | Delete Files | PRIV_DELETE_FILE |
| 4 | 16 | Edit Files | PRIV_EDIT_FILE |
| 5 | 32 | Create/Delete Playlists | PRIV_CREATE_PLAYLIST |
| 6 | 64 | **(unverified)** | PRIV_DELETE_PLAYLIST |
| 7 | 128 | Edit Playlists | PRIV_ADDTO_PLAYLIST |
| 8 | 256 | Start/Stop (connect/disconnect/move the Instance) | PRIV_STARTSTOP |
| 9 | 512 | Edit Users | PRIV_EDITUSERS |
| 10 | 1024 | **(unverified)** | PRIV_CHANGENICK |
| 11 | 2048 | **(unverified)** | PRIV_BROADCAST |
| 12 | 4096 | Playback | PRIV_PLAYBACK |
| 13 | 8192 | Enqueue | PRIV_ENQUEUE |
| 14 | 16384 | Skip Queue (prepend to Queue) | PRIV_ENQUEUENEXT |
| 15 | 32768 | Admin Queue | (missing) |
| 16 | 65536 | Edit Bot Settings | PRIV_EDITBOT |
| 17 | 131072 | Edit Instances | PRIV_EDITINSTANCE |

Bits 18 and up are unknown. The labels the web UI shows for bits 1, 6, 10 and 11, and whether 1.1f
has more flags (e.g. for scripts), can only be verified by black-box study of the running 1.1f
web UI.

## 3. Library

(S5 `File.php`, `Folder.php`, `Playlist.php`, `API.php`; S1 faq/general, whatsnew, youtube-dl.md; S2 `Track.js`)
- **Entry types**: uploaded file, URL entry (stream/radio, `type=url`), folder (`type=folder`).
  Folders nest through `parent`. Entries can be moved, renamed and deleted. Bulk operations are capped
  by `MaxBulkOperations`.
- **Track metadata** (S2): id, url, type, title, artist, album, genre, duration, track number,
  thumbnail, original filename, source URL, plus `tempTitle`/`tempArtist` (live metadata, e.g. a
  radio's now-playing). Editable via `PATCH /bot/files/{id}`. Thumbnail can be set from a URL or
  removed. Example responses also show codec, bitrate, channels, samplerate, filesize (S6).
- **Upload**: raw body to `POST /bot/upload`. On upload, files are "analyzed, indexed and stored in
  the data directory", with **deduplication** (S1 faq/general).
- **Add URL**: `POST /bot/url` (title + url + parent folder).
- **Download jobs** via youtube-dl (`/bot/jobs`: list, add, delete, clear finished). The web UI's
  "Upload → Download Files" page uses them (S1 youtube-dl.md).
- **External files** (1.0+): `ExternalFileBase` points at a directory (e.g. managed by SFTP).
  Files there are picked up automatically (S1 whatsnew, faq/general). Relevant to migration:
  a SinusBot Library can hold both internal store blobs and external references.
- **Playlists**: create, rename, delete, list entries, add a Track, remove an entry by position,
  clear (bulk). **Import from URL**, e.g. a public YouTube playlist (S1 faq/features). A Playlist has a
  `source` (S5). Playlist entries carry their own title/artist/album/url (S2 `PlaylistTrack`).
- **Radio stations**: a searchable station directory (`GET /bot/stations?q=`) returning name,
  URL, genre and bitrate (S5; example data S6). Stations are played as URLs or saved as URL entries.
- **Search**: `media.search`, max 20 results (S2). The chat `!search` command uses it.
- Download of a Track's file from the web UI: **(unverified)**. Not found in the sources.

## 4. Playback

(S2 `media.js`, `audio.js`; S5 `Instance.php`)
- Play a Track by id, play a URL (`playUrl`), play a Playlist from an index, next/previous, stop,
  seek, recent history (`/recent`).
- **Queue**: append, prepend ("play as next"), remove by position, clear, resume. The Queue takes
  priority. Playback falls back to the active Playlist when the Queue is empty (implied by
  `playQueueNext`/`clearPlaylist`; exact rules **unverified**).
- Repeat and shuffle toggles; volume set/up/down (0-100); mute; per-stream volume.
- youtube-dl integration: play (`yt`), stream without storing (`ytStream`), download into the
  Library and optionally play (`ytdl`), and enqueue variants. Works with any youtube-dl-supported site.
- **TTS**: `say(text, locale)` through an external URL service or the bundled offline Chromium TTS (1.0+).
- **Idle track** / **startup track**.
- **Audio filters** (FFmpeg filter strings), **recording** to file, **Icecast/HTTP web stream**
  (`streamToServer`, `/streamToken`, `EnableWebStream`).
- Speech recognition of preset voice commands, TS3 only, experimental (S1 speechrecognition.md).
- Ducking (lower the volume while others speak): settings field in S6 only, **unverified**.

## 5. Chat commands

The default command set is **not built into the binary**. It is the bundled script
`sinusbot-commands.js` v1.1.2 (MIT, Jonas Bögle; note: the brief attributes it to David
Kartnaller, who wrote `command.js`). It runs on the `command.js` library, which provides the
prefix (default `!`, changeable per Instance), `!help [filter]`, argument parsing, permission
filtering and throttling. Privileges required are in brackets ("A, B" = either, "A|B" = both).

| Command (aliases) | Purpose | Requires |
|---|---|---|
| `help [filter]` | List the commands the caller may use | none |
| `register <name>` | Create a User bound to the caller | registration enabled |
| `password` (`pass`) `<pw>` | Set own password | bound User |
| `whoami` | Show bound identities | none |
| `privileges` (`priv`, `privs`) | Show own privileges | none |
| `playing` | Show the current Track | none |
| `next`, `prev` (`previous`) | Skip | Playback |
| `search` (`s`) `<text>` | Search the Library | Playback, Enqueue |
| `play` (`p`) `<id or text>` | Play a Track | Playback |
| `playlist <name>` | Play a Playlist | Playback |
| `queue` (`q`) `[id or text]` | Enqueue, or resume the Queue | Playback, Enqueue |
| `queuenext` (`qnext`, `qn`) | Prepend to the Queue | Skip Queue |
| `stop` | Stop | Playback |
| `!stop` (typed `!!stop`) | Stop and clear the idle track | Playback\|Edit Bot Settings |
| `volume` (`vol`) `<n / up / down>` | Volume | Playback |
| `stream <url>` | Stream a URL | Playback |
| `say <text>`, `sayex <locale> <text>` | TTS | Playback |
| `ttsurl <url>`, `ttslocale <loc>` | TTS settings | Edit Bot Settings |
| `yt`, `ytstream` (`streamyt`), `ytdl`, `qyt`, `qytdl` `<url>` | youtube-dl play/stream/download/enqueue | Playback (+Upload Files for dl; Enqueue for q*) |
| `shuffle`, `repeat` | Toggle | Playback |
| `sub`, `unsub` | Subscribe self (subscription mode, TS3) | subscription mode on |
| `subchan`, `unsubchan` | Subscribe the channel | Edit Bot Settings |
| `mode <0/channel / 1/subscription>` | Transmit mode | Edit Bot Settings |
| `registration <on/off>` | Toggle chat registration | Edit Bot Settings |
| `prefix <p>` | Change the command prefix | Edit Bot Settings |
| `ping`, `version`, `reload` | Diagnostics, reload scripts | none / Edit Bot Settings |
| `join`, `disconnect` (`leave` on Discord) | Move to caller's channel / disconnect | Start/Stop |

Script options: disable all default commands; success reactions; Discord-only extras (now-playing
embeds with reaction buttons, song in status, web UI URL for covers). The bookmark script adds
`bookmark` / `resume` (§6). S1 says the web UI lists all commands under *Settings → Info → Commands*.

## 6. Bundled scripts (default-attached, identical in S3 and 1.1f)

| Script | Backends | What it does | Options |
|---|---|---|---|
| **AloneMode** | ts3, discord | When the Instance is alone in its channel, mute it or stop playback. When someone joins, unmute it or resume the same Track at the saved position | mode: mute only / stop playback |
| **Follow Me** | ts3, discord | Instance moves to whichever channel a listed client moves to | comma-separated client UIDs |
| **Welcome!** | ts3 | Greets a client on server join via private message or poke | message (`%n` = nickname), type |
| **Advertising (Text)** | ts3 | Posts one configured line every N seconds (min > 3), in order or at random, to the channel or the server | lines (BBCode), interval, order, target |
| **No Recording!** | ts3 | Kicks any client that starts recording | kick message |
| **Remember Last Channel** | ts3, discord | When the Instance is moved, stores that channel as its default channel | none |
| **Bookmarks!** | ts3, discord | `bookmark` saves the position in the current Track. `resume` seeks back to it | none |
| **SinusBot Commands** | ts3, discord | The default chat commands (§5); autorun | see §5 |
| **Command Library** (`command.js`) | ts3, discord | Command framework + `help`; autorun | not-found message, debug level |

**Scripting platform** (for brief open question 6): scripts declare a manifest (name, version,
author, backends, `autorun`, `hidden`, `engine` semver, `requiredModules` for restricted modules
such as db/fs/net, `vars` that render as a settings form in the web UI, `enableWeb` for a script's
own web pages, `voiceCommands`). They react to around 45 events: chat, poke, track start/end,
client move/away/record/mute/kick/ban, server group changes, channel changes, connect/disconnect,
speech, `api:*`/`public:*` HTTP hooks, websocket. Modules: engine, backend, media, audio, event,
store, http, net, ws, db, fs, crypto, format, helpers, graphics (S1 scripts.md, S2).

## Gaps and suggested follow-ups

1. **HTTP API reference is lost.** The apiDoc data for `sinusbot.com/api` was never captured by
   Wayback. The endpoint list here comes from the PHP wrapper and misses settings/field schemas.
   To get it: black-box observation of web UI → API traffic on a sandboxed 1.1f (allowed by §69d(3)).
2. **Privilege bits 1, 6, 10, 11** and anything above 17 are unverified. Read the labels in the
   1.1f user editor.
3. **Web-UI-only features** not covered by any doc found: script settings UI, the instance
   settings form (ducking, announce, description update, channel commander), the Library browser,
   themes/locales (S1 locales.md shows per-user language and a translation editor). These need
   black-box study.
4. Queue-vs-active-Playlist precedence and what "Admin Queue" allows are not specified.
