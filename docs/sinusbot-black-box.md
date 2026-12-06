# SinusBot black-box study (HTTP API, settings, privileges)

How a running SinusBot 1.1f behaves at its HTTP boundary, written in our own words. Companion
to [`sinusbot-library-format.md`](sinusbot-library-format.md), which covers the on-disk
database. This document does not repeat it.

- **Source:** the sandboxed SinusBot **1.1f** (status reports `"v":"1.1"`) in
  `.sandbox/sinusbot-testlib/`, a single bot with SQLite and one Instance. The Instance has the
  `discord` backend, because the sandbox has no TeamSpeak client and therefore allows only
  `discord`.
- **Method (black-box only, PROJECT-BRIEF.md §4):**
  1. We read the web UI assets the server sends to every browser (`/`, `/js/base.js`,
     `/js/partials.js`) to list the endpoints, labels and form fields.
  2. We called those endpoints with `curl` and a small Python client, logged in as admin and as
     a throwaway test User.
  3. We watched the effects in the container log, the SSE stream and the SQLite rows.

  We did not inspect the `sinusbot` binary in any way.
- **Limits of the sandbox:** it has no internet access, no TeamSpeak client and no Discord.
  Instances cannot connect, new Instances cannot be created, and anything that fetches remote
  content fails (radio list, youtube-dl, Discord token check). **Playback still runs:** a
  "running" Instance decodes Tracks with no audio sink. Position, Queue and Playlist progress
  are therefore observable.
- **Confidence:** a call marked "observed" was made and its response recorded. One marked
  **(not exercised)** is known only from the UI source. One marked **(unverified)** is our
  inference.

## Conventions of the HTTP API

- **Base path** `/api/v1`. Bot-scoped calls go under `/api/v1/bot/...`. Instance-scoped calls
  go under `/api/v1/bot/i/{instanceId}/...`.
- **Auth:** `Authorization: Bearer <token>`. The SSE stream instead takes the token as the
  `?stoken=` query parameter.
- **Token shape (observed):** 4 opaque bytes, then a JSON object, all base64-encoded. The JSON
  has `i` (User id), `b` (bot id), `u` (username), `t` (Unix time, apparently the issue time)
  and `s` (a 64-hex signature). It is not a standard JWT.
- **Status codes:**

  | Code | When |
  |---|---|
  | 200 | Success, and also many logical failures (see below) |
  | 201 | Some creations: User, Playlist with `importFrom`, Folder |
  | 403 | Missing privilege, with an empty body |
  | 404 | Unknown id on `/bot/files/{id}` |
  | 406 | Validation errors with a message |
  | 302 (redirect to `/`) | **Route does not exist**. This is how to tell a missing endpoint from a refused one |
  | 500 | Unhandled errors |

- **Logical failures usually arrive as HTTP 200** with `{"success": false}`, sometimes with
  `"error"` or `"message"`. Some calls report `success: false` and still do the work. Known
  cases: adding a single entry to a Playlist with `{"uuid": ...}`, and `volume/up` / `volume/down`.
- **Ids:**
  - Library entries, Playlists, Users and Instances use UUIDv4.
  - External-folder entries use a **40-hex SHA-1** instead (see §5).
- Each successful action is also logged as an audit line in the Instance or bot log. Examples:
  `PLAY [admin] <id> OK` and `FILE-DELETE [admin] (<id>) OK`. The same lines are pushed over SSE.

## 1. HTTP API map

`I` = Instance id. "UI" = used by the 1.1f web UI. Bodies are JSON unless stated.

### 1.1 Auth and session

| Method & path | Purpose | Request | Response (observed) |
|---|---|---|---|
| `GET /botId` | Pre-login discovery, no auth | none | `{defaultBotId, rnd, pub}` (`pub` empty) |
| `POST /bot/login` | Log in | `{username, password, botId}` | `{token, botId, success}`. Fails without a token if the User lacks bit 0 (Login). Missing fields → 406 `{"code":406,"error":"'username', 'password' or 'botId' not set"}` |
| `POST /bot/login` (SSO variant) | Exchange a one-time `transitToken` (from the page's query string) for a token. Used by a separate `sso` page | `{transitToken}` | (not exercised beyond a 406; probably a hosting-edition feature) |
| `GET /bot` | Bot info | none | `{id, allowedBackends: ["discord"]}`. The backends depend on whether a TS3 client is installed |
| `GET /bot/user` | The current User | none | The full User object (§3.4) plus `instancePrivileges` (map instanceId → bits) and `features` (bitmask; `4096` = addon store) |
| Logout | none server-side; the UI just drops the token | | |

### 1.2 Library: files, folders, URL entries, uploads, downloads

| Method & path | Purpose | Request | Response (observed) |
|---|---|---|---|
| `GET /bot/files` | The whole Library, flat (Tracks, URL entries, folders) | none | Array of `trackinfo`-shaped objects (see the library-format doc). The API omits `path`. External entries have `ext: true` |
| `GET /bot/files/{id}` | | | **302: not a route.** Only the list exists |
| `PATCH /bot/files/{id}` | Edit metadata or move | Any of `title, artist, album, genre, track` (int), `volume` (int, per-Track volume), `sfx` (bool), `parent` (folder id, `""` = root). Unknown keys are ignored | `{success:true}`. Works on folders (rename via `title`) and on external entries |
| `DELETE /bot/files/{id}` | Delete an entry | none | `{success:true}`. Fails with `success:false` for a **non-empty folder**. The blob in `store/` stayed on disk even when another entry no longer used it (we saw no deletion of shared blobs) |
| `POST /bot/bulk/files` | Bulk move or delete (UI multi-select) | `{op:"move", files:[ids], parent}` or `{op:"delete", files:[ids]}` | `{moved:n, success}` / `{deleted:n, success}` |
| `POST /bot/folders` | Create a folder | `{name, parent}` | 201 `{success, uuid}` |
| `POST /bot/url` | Add a URL entry | `{url, title, parent?, noCheck?}` (`noCheck:true` is sent by the radio and hotkey paths) | `{success, uuid}`. Local paths and `file://` URLs → `success:false` |
| `POST /bot/upload?folder=&playlist=&filename=` | Upload one file. The raw bytes are the body, with the file's MIME type as `Content-Type` | Raw body. `filename` becomes `filename` and the default title (extension stripped). `folder` sets the parent. `playlist` **also appends the new Track to that Playlist** | The created entry (with `path` = SHA-256 blob name). Identical bytes reuse the same blob but get a new entry |
| `GET /bot/uploadInfo` | Upload size limit | none | `{maxSize}` (= `UploadLimit`, 80 MiB) |
| `GET /bot/jobs` | youtube-dl download jobs | none | Array of `{uuid, url, size, perc, status, trackuuid, msg, eta, bw, play, done, temp, queue}` |
| `POST /bot/jobs` | Add a download job | `{url}` | 406 `{success:false, uuid}` here: the job is created and immediately errors with "youtube-dl not available" |
| `DELETE /bot/jobs` | Clear finished jobs | none | `{success:true}` |
| `DELETE /bot/jobs/{id}` | Cancel a job | none | (not exercised) |
| `GET /bot/searchExt?q=&t=` | "External" search (search plugins, e.g. YouTube) shown under the local results | none | `[]` here. Results carry `url, title, plugin, coverUrl, sig` |
| `GET /bot/pluginData?plugin=&url=&sig=&botId=` | Proxy for cover images of external search results | none | `{success:false}` here |
| `GET /cache/{thumbnail}` | Thumbnail images (not under `/api`) | | |
| `POST /bot/refresh` | Exists (200, empty body). **It did not** re-scan the external folder | none | (purpose unknown) |

### 1.3 Playlists

| Method & path | Purpose | Request | Response (observed) |
|---|---|---|---|
| `GET /bot/playlists` | All Playlists with entries | none | `[{uuid, name, source, entries:[{artist,title,album,duration,genre,url:"track://<id>",file:<id>}], count}]`. Empty Playlist: `entries:null` |
| `GET /bot/playlists/{id}` | One Playlist | none | Same shape. **`count` is 0 here** even when entries exist |
| `POST /bot/playlists` | Create | `{name}` or `{name, importFrom:url}` | `{success, uuid}`. With `importFrom`: HTTP 201, and `source` = the URL. The UI says a matching sub-folder is created in the Library. Offline it stays empty |
| `POST /bot/playlists/{id}` | Append Library entries | `{uuids:[...]}` → `success:true`. `{uuid}` → `success:false` **but appended** | |
| `POST /bot/playlists/{id}/move` | Reorder | `{index, target}`. Observed: `{0→2}` on `[A,B,C]` gave `[B,A,C]`, so the entry lands *before* the entry at `target` | `{success:true}` |
| `DELETE /bot/playlists/{id}/{pos}` | Remove the entry at 0-based position | none | `{success:true}` |
| `POST /bot/bulk/playlist/{id}/files` | Bulk remove entries | `{op:"delete", files:[positions]}` | `{success:true}` |
| `PATCH /bot/playlists/{id}` | Rename, or re-run the import | `{name}` or `{update:true}` | `{success:true}` / empty 200 |
| `DELETE /bot/playlists/{id}` | Delete | none | `{success:true}` |

Playlist entries that point at a deleted Library entry stay in place (a dangling `track://`
reference). We saw this after an external file was moved away.

### 1.4 Instances and lifecycle

| Method & path | Purpose | Request | Response (observed) |
|---|---|---|---|
| `GET /bot/instances` | List | none | `[{backend, uuid, name, nick, running, playing, mainInstance, licenseId, serverHost, serverPort, privileges:{userId:bits}}]` |
| `POST /bot/instances` | Create | `{backend:"ts3"\|"discord", nick, token?, clientId?}` | Disallowed backend → `{success:false}`. Discord without a token → 406 "a valid bot token is required". With a token, it is checked online ("Could not connect to Discord"). **Creation not observed** |
| `DELETE /bot/instances/{I}` | Delete | none | On the only Instance: `{success:false, error:"To delete this instance, please create another one first."}`. The UI hides Delete for `mainInstance` |
| `POST /bot/i/{I}/spawn` | Start (connect) | none | `{success:false, error:"Instance not yet configured properly."}` while the Discord `authId` is empty |
| `POST /bot/i/{I}/respawn` | Restart | none | `{success:true}`, and the Instance became `running` |
| `POST /bot/i/{I}/kill` | Stop (disconnect) | none | `{success:true}` |
| `POST /bot/i/{I}/restart` | | | 302: not a route |
| `GET /bot/i/{I}/status` | Live state (polled every 5 s unless SSE is up) | none | See §2.3 |
| `GET /bot/i/{I}/settings`, `POST .../settings` | Settings | see §2 | |
| `GET /bot/i/{I}/channels` | Channel tree with clients, for the default-channel picker and identity binding | none | `[{id, name, parent, order, disabled, clients:[{uid, nick,...}]}]`. Offline: one dummy "no audio" entry |
| `POST /bot/i/{I}/avatar` | Upload an avatar (raw image body, ≤ 3 MiB in the UI) | | (not exercised) |
| `DELETE /bot/i/{I}/avatar` | Remove the avatar | none | `{success:false, error:"Could not delete avatar."}` (not connected) |
| `GET /bot/i/{I}/log`, `GET /bot/log` | Ring buffer of log lines | none | Array of `{m, t, s}` (message, time, severity). Here it was all `null`/0: the ring is not populated with startup lines |

### 1.5 Playback control

All are `POST /bot/i/{I}/...` with an empty body. All were observed returning `{success:true}`
unless noted.

| Path | Effect (observed) |
|---|---|
| `play/byId/{id}` | Play a Library entry. With `?dir=1` (UI "play folder") it starts at a random Track in the folder and continues in the folder (unverified) |
| `play/byList/{playlistId}/{pos}` | Play a Playlist from position `pos`. `status.playlist` and `playlistTrack` are set, and the Playlist stays active afterwards |
| `playUrl?url=&title=&plugin=` | Play a URL as a Stream, without a Library entry (radio and external search). Local paths are refused |
| `stop` | Stop. Position resets to 0 |
| `pause` | Pause. Exists, but the 1.1f UI never calls it (its play button toggles `stop` / `play`) |
| `playNext`, `playPrevious` | Skip forward or back (Queue first, then the active Playlist) |
| `volume/set/{0-100}` | Set the volume. Values above 100 are clamped to 100 |
| `volume/up`, `volume/down` | ±5. Response `{success:false, volume:n}`, but the change applies |
| `seek/{percent}` | Seek to a **percentage** of the duration, not to milliseconds (`seek/50` on a 60 s Track → position ≈ 30 000 ms) |
| `repeat/{0\|1}`, `shuffle/{0\|1}` | Toggle. The UI refuses to toggle shuffle when no Playlist is active |
| `mute/{0\|1}` | Mute. Reflected as `status.muted`. Not used by the 1.1f UI |
| `say` | TTS: `{text, locale}` |
| `event/{name}` | Send a custom event to scripts. The body is JSON. The UI's hidden debug console uses it, and scripts may return log lines. Our test call → 500 (no script handles it) |
| `streamToken` | Returns `{success, token}` for the browser web-stream player |
| `arc/1` | Enables "ARC" (meaning unknown; hidden hotkey) |

Web stream: `GET /bot/i/{I}/stream/{token}` serves Ogg/Opus to an `<audio>` element. A variant
under `/api/v1/b/bot/i/{I}/stream/{token}` feeds a WASM Opus decoder. Neither was exercised;
`EnableWebStream` is off.

### 1.6 Queue

| Method & path | Effect (observed) |
|---|---|
| `GET /bot/i/{I}/queue` | Array of **full Track objects, including `path`** |
| `POST /bot/i/{I}/queue/append/{id}` | Append. **If the Instance is idle, playback of the Queue starts at once** |
| `POST /bot/i/{I}/queue/prepend/{id}` | Insert at the front ("Enqueue next") |
| `DELETE /bot/i/{I}/queue/{index}` | Remove by 0-based index. An index out of range still returns `success:true` |
| `PATCH /bot/i/{I}/queue` | The UI's "clear Queue" sends `[]` here, but in 1.1f it is **302 (no such route)**. Clearing works only by deleting entries one by one |
| Reorder | **No Queue reorder endpoint exists** (only Playlists have `move`) |

`status.queueLen` and `status.queueVersion` (a counter bumped on every change) let clients
notice changes.

### 1.7 Users and privileges

| Method & path | Purpose | Request | Response (observed) |
|---|---|---|---|
| `GET /bot/users` | List | none | Array of User objects. `salt`, `password` and `hash` are blanked |
| `POST /bot/users` | Create | `{username, password, privileges, tsuid}` | 201 `{success:true}` |
| `PATCH /bot/users/{id}` | Edit | Any of `privileges`, `password`, `tsuid`, `tsgid`. Changing `username`, `isAdmin` or `locked` makes the **whole call fail** (`success:false`) | The updated User object |
| `DELETE /bot/users/{id}` | Delete | none | `{success:true}`. Leaves the User's per-Instance override as an orphan in the Instance config |
| `PATCH /bot/i/{I}/users/{userId}` | Set a per-Instance privilege override | `{privileges}` | `{success:true}` |

### 1.8 Scripts and addons

| Method & path | Purpose | Response (observed) |
|---|---|---|
| `GET /bot/i/{I}/scripts` | Installed scripts and their metadata | Map name → `{name, version, description, author, vars:[{name,title,type,options?,default?,placeholder?,conditions?}], autorun?, backends, date, offset, engine, requiredModules}` |
| `GET /bot/i/{I}/scriptSettings` | Per-Instance script config | Map name → `{enabled, settings:{var:value}, status, allowedPrivileges}` (`{}` when never saved) |
| `POST /bot/i/{I}/scriptSettings` | Save it | Body: map name → `{enabled, settings}`. Scripts left out of the body are dropped from the map |
| `GET /bot/storeVersion` | Installed addon versions | `[]` |
| `GET /bot/storeDownload?rid=&vid=` | Install an addon from the forum store | (not exercised) |
| `GET https://forum.sinusbot.com/store?v=` | The UI fetches the store catalogue straight from the forum | (offline) |

### 1.9 Misc

| Method & path | Purpose | Response (observed) |
|---|---|---|
| `GET /bot/info` | Limits and system info | `{bot:{id, alias, spaceUsed (string, bytes), limitSpace, limitFiles, limitPlaylists, limitInstances, limitUsers, limitDownloadRate, limitDownloadSize, locked, deleted, disallowDownload, disallowStreaming, downloadedBytes, statHTTPRequests, statPlayCount, statCommandCount, allowedBackends, disallowRegistration}, usageMemory, system:{codecs[], formats[]}}` |
| `GET /bot/stations?q=` | Radio directory search | Empty 200. The server logged a recovered crash because the station data could not be downloaded offline |
| `GET /events?stoken=` | **Server-Sent Events**: the UI's real-time channel | Events `status` (id = Instance; data = the status JSON), `ilog` (Instance audit line), `log` (bot log), `info` (toast), `track` (new upload), `reload-files`, `reload-playlists` |
| `GET /api/v1/themes.js`, `GET /api/v1/locales.js` | UI theme list and extra locales | `locales.js` is empty |
| Rules: `GET/POST /bot/i/{I}/rules`, `PUT/DELETE /bot/i/{I}/rules/{id}`, `GET /bot/rules/events`, `GET /bot/rules/actions` | An event → action rule editor still present in the UI code. Its menu entry is commented out | **All 302: removed in 1.1f** |

## 2. Instance settings

### 2.1 `GET /bot/i/{I}/settings` (observed fields)

| Field | Type | Default seen | Meaning | Writable via POST |
|---|---|---|---|---|
| `backend` | string | `discord` | `ts3` or `discord` | no (ignored) |
| `name` | string | `""` | Display name in the UI (falls back to `nick`). The UI limits it to 30 characters | yes |
| `nick` | string | `SinusBot` | The bot's nickname on the Voice server. The UI limits it to 30 characters | yes |
| `mode` | int | `0` | Transmit mode. `0` = to channel, `1` = subscription mode (via whisper). Offered only when `status.modes == 1` and the backend is ts3 | yes |
| `serverHost`, `serverPort`, `serverPassword` | string, int, string | `127.0.0.1`, `9987`, `""` | Voice server address. The UI splits `host:port`, and disables both fields while the bot is running | yes |
| `channelName` | string | `""` | **Default channel id** (despite the name). The UI fills it from `/channels` | yes |
| `channelPassword` | string | `""` | Password for that channel | yes |
| `identity` | string (base64) | generated | The TeamSpeak identity. **Sensitive** | an invalid value was silently ignored. A valid one: (unverified) |
| `identityLevel` | int | `9` | Security level of the identity. Shown read-only | no |
| `updateDescription` | bool | false | Put the current Track into the bot's client description (ts3) | yes |
| `announce`, `announceString` | bool, string | false, `""` | Announce each Track in chat. Placeholder `%s` (UI hint "Now playing: %s") | yes |
| `enableDucking`, `duckingVolume` | bool, int % | false, 50 | Lower the volume while others talk. The stored name is `duckingEnabled` | yes |
| `channelCommander` | bool | false | Become channel commander (ts3) | yes |
| `stickToChannel` | null | null | Not in the UI. Ignored on POST | no |
| `ttsExternalURL`, `ttsDefaultLocale` | string | `""` | External TTS URL template, with placeholders `__TEXT` and `__LOCALE` (see the research notes), and the default locale | yes |
| `ttsVolume` | int | 0 | TTS volume offset. The UI placeholder is "-0", so it is probably in dB (unverified). `-5` was accepted | yes |
| `fadeTime` | int ms | 0 | Cross-fade duration. 0 = off | yes |
| `commandPrefix` | string | `!` | Chat command prefix | yes |
| `ignoreChatServer`, `ignoreChatPrivate`, `ignoreChatChannel` | bool | false | Ignore commands from that chat type | yes |
| `idleTrack`, `startupTrack` | string | `""` | `track://<id>` or `playlist://<id>`. Played when idle or on startup. `""` clears it | yes (partial POST) |
| `script` | null | null | Legacy. Ignored | no |
| `licenseId` | null | null | Licence binding (legacy). Ignored | no |
| `authId` | string | (absent until set) | **Discord bot token / application auth**. Set by the Discord wizard via `POST settings {authId}`. Returned by GET once set | yes |

### 2.2 `POST /bot/i/{I}/settings` behaviour

- The save is **partial**. Any subset of the writable fields may be sent; unknown keys
  (`bogusField`) and read-only keys (`backend`, `identityLevel`, `licenseId`, `script`,
  `stickToChannel`, `volume`, `repeat`) are silently ignored. Response `{success:true}`.
- The UI sends the whole object back after converting `serverPort`, `fadeTime` and `mode` to
  integers.
- For a **Discord Instance**, every save first checks the Discord credentials online. With an
  empty `authId`, *every* save failed with "Could not connect to Discord. Please try again
  later." and nothing was stored. After we put a fake `authId` into the stored config, saves
  went through. The check therefore seems to run only when no `authId` is set (unverified for
  a changed `authId`).
- Volume, repeat, shuffle and mute are **not settings**. They are playback state (§1.5), stored
  in the Instance config as `volume`, `repeat`, `shuffle` and `playFlags`.
- Stored-only keys that the GET does not expose (from the `instances.config` row): `host`,
  `port`, `token`, `bannerToken`, `bannerTemplate`, `scriptBlacklist`, `scriptWhitelist`,
  `scriptSettings`, `userPrivileges`, `currentTrack`, `currentPlaylist`,
  `currentPlaylistTrack`, `currentPosition`, `queue`, `recent` (history of played ids),
  `running`, `playing`, `playFlags`. Note the name differences between GET and storage:
  - `channelName` ↔ `serverChannel`
  - `channelPassword` ↔ `serverChannelPassword`
  - `enableDucking` ↔ `duckingEnabled`

### 2.3 `GET /bot/i/{I}/status`

`{v, currentTrack (full entry or null), position (ms), running, playing, playlist (id or ""),
playlistTrack (index, -1 if none), shuffle, repeat, volume, needsRestart, queueLen, queueVersion,
modes, downloaded, serverUID, flags, muted, connStatus:{status, connectedTime, latency,
packetLoss, packetLossS2C, packetLossC2S, bytesSent, bytesRecv, bandwidthSent, bandwidthRecv,
channelId}, streamListeners, idleTrack, startupTrack}`.

The UI reads three `flags` bits: 256 (could not read server groups; needs
`b_virtualserver_servergroup_client_list`), 512 (accused of flooding) and 1024 (banned).
`currentTrack.tempTitle` / `tempArtist` (live Stream metadata) take precedence in the player
bar.

**Observed playback semantics:**
- Once a Playlist has been started, it stays "active". After a single-Track play ended,
  playback continued "from playlist".
- An idle Instance starts playing the Queue as soon as something is appended.

## 3. Privileges

### 3.1 Bits (labels from the 1.1f user editor; behaviour from calls as a test User)

The test User held bit 0 (Login) plus the bit under test, and ran about 30 calls each time.
"Gates" lists the calls that changed from 403 to success when the bit was added.

| Bit | Value | UI constant | UI label | Shown in editor | Gates (observed) |
|---|---|---|---|---|---|
| 0 | 1 | `PRIV_LOGIN` | Login | yes | Login itself (privileges 0 → login refused). Without further bits a User can still list files, Playlists, Instances, status, Queue, info, bot log, jobs and scripts |
| **1** | 2 | `PRIV_LIST_FILE` | **List files** | **hidden** (`enabled:false`) | **Nothing**: listing worked without it |
| 2 | 4 | `PRIV_UPLOAD_FILE` | Upload files | yes | Create folder (and upload, add URL; unverified separately) |
| 3 | 8 | `PRIV_DELETE_FILE` | Delete files | yes | `DELETE /bot/files/{id}` |
| 4 | 16 | `PRIV_EDIT_FILE` | Edit files | yes | `PATCH /bot/files/{id}`. The UI also hides the Tag-Editor without it |
| 5 | 32 | `PRIV_CREATE_PLAYLIST` | Create / delete playlist | yes | Create, rename and **delete** a Playlist |
| **6** | 64 | `PRIV_DELETE_PLAYLIST` | (none) | **not in the editor at all**; the constant is defined but unused | **Nothing**: deleting a Playlist needs bit 5; bit 6 alone did nothing |
| 7 | 128 | `PRIV_ADDTO_PLAYLIST` | Edit playlist | yes | Add and remove Playlist entries |
| 8 | 256 | `PRIV_STARTSTOP` | Start / stop Bot | yes, per Instance too | `kill` (`spawn`/`respawn` presumably too; unverified) |
| 9 | 512 | `PRIV_EDITUSERS` | Edit users | yes | `GET /bot/users` and the user management calls |
| **10** | 1024 | `PRIV_CHANGENICK` | **Change nickname** | **hidden** (`enabled:false`, marked per-Instance) | **Nothing**: a nick change through settings still needs bit 16 |
| **11** | 2048 | `PRIV_BROADCAST` | **Broadcast messages** | **hidden** (`enabled:false`) | **Nothing** found (no broadcast endpoint exists in 1.1f) |
| 12 | 4096 | `PRIV_PLAYBACK` | Playback | yes, per Instance too | Volume, play, `say` (TTS) and the other playback calls |
| 13 | 8192 | `PRIV_ENQUEUE` | Enqueue | yes, per Instance too | `queue/append` |
| 14 | 16384 | `PRIV_ENQUEUENEXT` | Skip queue | yes, per Instance too | `queue/prepend` |
| 15 | 32768 | `PRIV_ADMINQUEUE` | Admin queue | yes, per Instance too | `DELETE queue/{index}` |
| 16 | 65536 | `PRIV_EDITBOT` | Edit bot settings | yes, per Instance too | GET and POST Instance settings. Also gates the UI menus for Instance settings, bot and Instance logs, and scripts |
| 17 | 131072 | `PRIV_EDITINSTANCE` | Manage instances | yes | `POST /bot/instances` (got past 403 to validation) and the Instances page |
| 18–30 | | (none) | (none) | | Nothing changed with all of them set. The admin has `2147483647` (all 31 bits) and `isAdmin: 1` |

**Conclusion for bits 1, 6, 10, 11:** they are named in the UI (`List files`, (delete
playlist), `Change nickname`, `Broadcast messages`), but **no 1.1f HTTP call checks them**. The
editor hides all four. They are probably legacy flags from older SinusBot versions. Scripts
can still read them, since the scripting API exposes the raw privilege mask.

### 3.2 Per-Instance overrides (`userPrivileges`)

- **Shape:** `instances.config.userPrivileges` is a map from User UUID to an integer bitmask,
  for example `{"e6e8095e-…": 12288}`.
- **How it is exposed:**
  - `GET /bot/instances` returns it as `privileges`.
  - `GET /bot/user` returns the current User's view, keyed the other way round, as
    `instancePrivileges: {instanceId: bits}`.
- **How it is set:** `PATCH /bot/i/{I}/users/{userId} {privileges}`. The UI XORs one bit at a
  time.
- **Persistence:** the change reached SQLite only when the Instance config was flushed; we saw
  it after stopping the container. The API reflects it immediately.
- **Effective rights:** for Instance-scoped calls, the effective mask is the global mask OR the
  Instance's mask. Observed:
  - global 1 + Instance 4096 → volume and `say` allowed;
  - global 1 + Instance 65536 → settings allowed.
- **Global-scoped calls ignore Instance bits.** Instance 4 (upload), 16 (edit file) and 512
  (users) granted nothing.
- **Which bits the UI offers per Instance:** the bits marked "per Instance" in §3.1 (Enqueue,
  Skip queue, Admin queue, Playback, Start/stop, Edit bot settings). It shows them only when
  the Instance has a licence or `status.modes == 1`.

### 3.3 Other User fields

- **Bindings:** `tsuid` (TS identity UID, picked from online clients via `/channels`) and
  `tsgid` (server group id).
- **Bookkeeping:** `locked`, `isAdmin`, `created`, `createdBy`, `lastchange`, `lastchangeBy`,
  `lastLogin`, `passwordTimestamp`.
- **Feature flags:** `features` (bitmask; 4096 = `FEATURE_STORE`) appears only on
  `GET /bot/user`.
- **Read-only over the API:** `username`, `isAdmin` and `locked` cannot be changed.

### 3.4 User object

`{id, tsuid, tsgid, locked, username, salt, password, hash, passwordTimestamp, created,
createdBy, lastchange, lastchangeBy, privileges, isAdmin, lastLogin}`. The secret fields are
blank in lists. `GET /bot/user` returns the caller's own salt and hash.

## 4. Web-UI-only features

These are features the UI offers beyond the documented chat-command and scripting surface,
or that work differently there.

- **Per-Track volume and "SFX" flag** (Tag-Editor fields `volume` and `sfx`).
  - **An `sfx` Track plays over the current Track without replacing it.** We played a long
    Track, then an sfx Track: the status kept the long Track as `currentTrack`, and playback
    continued.
  - This is SinusBot's closest thing to our **Sound**.
- **Hierarchical Library management.** Folders can be created, renamed and moved; entries can
  be moved by drag and drop. A bulk mode covers multi-select, copy and paste to move, and bulk
  delete. "Play folder" starts at a random Track in a folder.
- **Uploads:**
  - drag and drop onto a Playlist uploads and appends in one step;
  - a 3 MiB client-side limit applies to avatars;
  - an upload queue shows progress.
- **youtube-dl download jobs**, with live progress, cancel and clear, and **Playlist import
  from a URL** (`importFrom`, re-runnable with "Update Playlist").
- **Startup and idle playback** can be set per Track or per Playlist from context menus
  ("Play on startup", "Play when idle").
- **Radio station directory** (search, play, add to Library) and **external search** through
  search plugins, with cover proxying (`searchExt`, `pluginData`, `playUrl` with `plugin`).
- **Discord setup wizard** (bot token and an OAuth invite link built from `authId`).
- **Instance management:**
  - pin Instances (stored in the browser);
  - switch between Instances;
  - see an Instance's connection details (`connStatus`).
- **Logs:** a bot log and per-Instance logs, plus a **live SSE console**. It is a hidden
  hotkey `°`, and it sends `event/{name}` with a JSON payload to scripts.
- **Script manager:**
  - enable or disable scripts per Instance;
  - auto-generated settings forms built from each script's `vars` (types such as `string`,
    `select`, `checkbox` and `number`, with `conditions` for showing fields);
  - an addon store backed by forum.sinusbot.com.
- **Personal settings:** language, theme, and an **in-browser locale editor**
  (`tools.localeedit`, saved to localStorage).
- **Info page:** limits, disk usage, memory, the codec and format list, a changelog, and a
  legacy command reference.
- **Browser web-stream listening** (`streamToken` + Ogg/Opus stream; hidden hotkey
  `i d d q d`; needs `EnableWebStream`).
- **Hidden hotkeys:**
  - `s a y` / `alt+s` for TTS;
  - `alt+u` to add a URL;
  - `alt+c` to send a script event;
  - `s t r e a m` to turn on "ARC";
  - Vim-like navigation (`q` to enqueue the selection, `n f` for a new folder, and others).
- **Not present in 1.1f:**
  - Queue reorder;
  - Queue clear (the UI calls a route that does not exist);
  - pause (the API has it, the UI does not use it);
  - the rule editor (UI code exists, routes removed).

## 5. External music folder (`ExternalFileBase`): resolved

**What happened before:** when this study started, the live `config.ini` had
`ExternalFileBase = ""`. The earlier setting `"/external/"` had not survived. SinusBot appears
to rewrite `config.ini` in a normalised form (every key present) when it starts, which may be
how the value was lost; we did not confirm this.

After we set `ExternalFileBase = "/external/"` again and restarted, SinusBot logged
`starting file sync...`, then `adding new folder: Genre`, `adding new file:
Genre/ext-one.mp3`, and so on.

**Observed behaviour:**
- **Sync runs only at startup.** A file added while the bot ran was not picked up. Our guesses
  at a re-scan route (`/bot/sync`, `/bot/rescan`, `/bot/files/sync`, `/bot/refresh`, …) found
  nothing; `POST /bot/refresh` exists but did not sync. The next restart logged `adding new
  file: Genre/ext-three.mp3`.
- **The directory tree becomes Library folders.** External folders and files are ordinary
  `storage_files` rows with `trackinfo.ext: true`:
  - **`path` is the path relative to `ExternalFileBase`**, not a blob hash;
  - `filename` is the base name;
  - files keep their tags (title and artist were read);
  - folders get `v: 0` and empty `SearchRef`;
  - `createdby` is empty.
- **Ids are deterministic:** `uuid` = **SHA-1 hex of the relative path**. Examples:
  - `sha1("Genre")` = the Genre folder;
  - `sha1("Genre/Sub Folder/ext-two.flac")` = that file.
- **Edits stick while the file stays put.** A title edited via `PATCH` survived a restart.
- **Moving or renaming a file creates a new entry.** The next sync logged `adding new file:
  ext-three-moved.mp3` and `removing file: ext-three.mp3`. The old entry, its edits and its
  Playlist membership went away; the Playlist entry was left dangling.
- **Deleting an external entry via the API removes the row only.** The file stays (our mount
  is read-only), so the next sync would re-add it.
- **External entries behave like Tracks in the API.** They can be added to Playlists, edited
  and played. They are distinguished only by `ext: true`.
- **Local paths are not Streams:** `POST /bot/url` and `playUrl` with `/external/...` or
  `file:///external/...` were refused (`EnableLocalFS = false`; not tried with it on).

## Changes made to the sandbox

- `app/config.ini`: `ExternalFileBase = "/external/"` (restored, now effective). `TS3Path` was
  set to a dummy briefly and then reverted. With it set, SinusBot refused to start: "Library
  not found… Sanity checks failed", because it wants to download a TS3 helper library from
  dl.sinusbot.com, so **a TS3 backend is impossible offline**.
- The Library gained the external entries: folders Genre and Sub Folder, plus `ext-one.mp3`
  and `ext-two.flac`. `external/` is back to its original two files.
- In the Instance config (SQLite), we set `authId = "fake-auth-id"` to unblock settings saves.
  Settings were reset to their original values afterwards.
- Leftovers in the Instance config:
  - `scriptSettings` now holds `alonemode: {enabled:false, settings:{mode:1}}`;
  - `userPrivileges` holds an orphan override for the deleted test User;
  - `recent`, `currentTrack`, `volume` (now 40) and `currentPlaylist` changed through
    playback.
- The test User, the test Playlists, the test folder, URL entries and uploads were created and
  deleted again. No job remains. The container is stopped.

## Not determined

- Creating and deleting a second Instance; `spawn` with a real backend; avatar upload; the
  identity write path. All are blocked offline (TS3 needs a downloaded library, Discord needs
  an online token check).
- Whether bits 1, 6, 10 and 11 are checked anywhere outside the HTTP API (e.g. by chat commands
  or scripts in older versions). In 1.1f no HTTP call checks them.
- The exact semantics of `ttsVolume` units, `arc`, `POST /bot/refresh`, `stickToChannel` and
  `script`, and of the `Ephemeral` / `DeleteAfter` / `Loop` / `DisableReconnect` /
  `RewrittenTo` / `Callback` / `Alias` entry flags.
- `seek`: the reported position jumped to the target and then seemed to fall back in later
  polls. With no audio sink we cannot tell whether seeking really works.
- What `play/byId?dir=1` continues with after the first Track.
- Whether shared upload blobs are ever garbage-collected.
- How a YouTube-imported Playlist and a downloaded Track look (no internet). The import route
  sets `source`.
- How SSO `transitToken` login and `GET /bot/storeDownload` work.
- Whether `config.ini` is really rewritten at startup, and why the original
  `ExternalFileBase` value was lost.

## Importer and feature implications for acoustic-bot

- **External-folder entries are not blobs.**
  - Import them by `path` relative to `ExternalFileBase`. We need that setting from the user's
    `config.ini`, or we ask for it.
  - Copy them into the Library as ordinary Tracks: acoustic-bot v1 has no external folder
    (decided in "v1 feature list and phase order", #14).
  - Their 40-hex SHA-1 ids differ from upload UUIDs, so the importer must accept both id forms
    in Playlists, `idleTrack`/`startupTrack` and queues.
- **Expect dangling `track://` references** in Playlists, because SinusBot does not cascade
  deletes or external renames. Skip them and report them.
- **Import `sfx` Tracks as Sounds** (soundboard), and carry over the per-Track `volume`.
  Neither is in the scripting docs.
- **`idleTrack`/`startupTrack`** can be `track://` or `playlist://`. Import both. Our settings
  need "idle" and "startup" sources that accept a Track or a Playlist.
- **Privilege mapping:** map 1.1f's effective bits only (0, 2–5, 7–9, 12–17). **Drop bits 1, 6,
  10 and 11** (no observable effect). Treat bit 5 as covering Playlist deletion too. Treat
  `isAdmin` or a full mask as Owner/admin.
- **Per-Instance overrides:** import them as Instance-scoped Grants, OR-combined with the
  global ones. Only Instance-scoped bits matter (playback, the three queue bits, start/stop,
  edit settings). Skip orphans whose User no longer exists.
- **Instance settings to import:**
  - `nick`, `name`, server, channel and passwords;
  - `commandPrefix`, `ignoreChat*`, `announce*`, `updateDescription`, `channelCommander`;
  - ducking, `fadeTime`, TTS, `mode`;
  - the playback state (`volume`, `repeat`, `shuffle`).

  Note the storage names (`serverChannel`, `duckingEnabled`) when reading SQLite directly.
  Treat `identity` and `authId` (the Discord token) as secrets.
- **The HTTP API is a usable importer fallback** when the database cannot be read (e.g. a MySQL
  backend):
  - `GET /bot/files`, `/bot/playlists`, `/bot/users`, `/bot/instances`, `/bot/i/{I}/settings`
    and `/scriptSettings` cover everything except blobs, password hashes and `identity`
    secrets;
  - note that `/bot/files` omits the blob `path`, so the database or `store/` is still needed
    for upload blobs.
- **Features to replicate or improve on:**
  - SSE live status, with a Queue version counter;
  - seek by percentage (we should offer milliseconds);
  - Queue reorder and clear (SinusBot lacks both);
  - URL/Playlist import via youtube-dl;
  - a re-scan trigger for watched folders (SinusBot scans only at startup);
  - stable ids for external files that survive moves (SinusBot's path-hash ids do not).
