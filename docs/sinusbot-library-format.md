# SinusBot library format (as observed)

How SinusBot 1.1f stores its Library, Playlists, Users and Instances on disk, written in our own
words from inspecting a test data directory. Input for the SinusBot → acoustic-bot importer.

- **Source:** the synthetic test library from the wayfinder task "Build a test SinusBot library"
  (#9), snapshot `data-20261206.tar.bz2`, examined on a copy. Black-box and data-level inspection
  only (`file`, `ffprobe`-level checks, `sqlite3 .schema`, reading rows); no decompilation
  (PROJECT-BRIEF.md §4).
- **Confidence:** everything below was observed on SinusBot **1.1f** with a **SQLite** backend and
  **one bot**. Our production SinusBot may be an older 1.x build; check its `.schema` against this
  before relying on it. Items marked **(unverified)** were not exercised.

## Directory layout

```
data/
├── db/
│   ├── global.sqlite          # one row per bot: bot-level limits and flags
│   └── <botId>.sqlite         # everything else: Library, Playlists, Users, Instances, …
├── store/<botId>/<sha256>     # audio blobs, one per distinct file content
├── cache/<sha256>.png         # thumbnails (embedded cover art)
├── ts3/<botId>/               # empty here (TS3 client state; no client was installed)
└── tmp/                       # empty
```

A **bot** (`botId`, a UUID) is SinusBot's top-level tenant. A normal install has exactly one; its
id is the `defaultBotId` the HTTP API reports. It owns the Library, Users and Instances, so it
corresponds to our **Host**. Everything is scoped by it: the DB file name and the `store/`
subfolder are both the `botId`.

## Audio blobs (`store/<botId>/`)

- **Original bytes, unchanged.** Every blob was byte-identical to the uploaded file: no
  transcoding, no tag rewriting. Formats seen: MP3 (ID3v2.3/2.4), Ogg Vorbis, Ogg Opus, M4A
  (AAC), FLAC, WAV.
- **Content-addressed.** The blob's file name is the lowercase hex **SHA-256 of its bytes**. Two
  uploads of identical bytes share **one blob** but stay **two Library entries** (two UUIDs).
- **No extension, no original file name.** The original filename isn't stored anywhere (the raw
  upload endpoint doesn't transmit it). An untagged file therefore arrives with an empty title.
- Editing a Track's metadata in SinusBot **never touches the blob**: edits live only in the DB.

Importer consequence: to read a Track's audio, use `store/<botId>/<path>` where `path` comes from
the Track's `trackinfo` JSON (see below), and sniff the format from the bytes, not a name. Verify
integrity by re-hashing: the name is the expected SHA-256.

## Thumbnails (`cache/`)

`cache/<sha256>.png`: the embedded cover art extracted on upload (here byte-identical to the
cover we embedded), named by its own SHA-256. Referenced from `trackinfo.thumbnail`. Only files
with embedded art have one.

## `<botId>.sqlite`

All timestamps are TEXT like `2026-12-06 17:38:51.160549213+00:00`. Columns typed `STRING` are
SQLite TEXT. `createdby` / `lastchangeby` hold a **User UUID**.

### `storage_files`: the Library

One row per Library entry: Tracks, URL entries **and folders**.

| Column | Meaning |
|---|---|
| `uuid` | entry id; Playlists and the API refer to it |
| `type` | `file` (uploaded Track), `url` (stream / radio / web link), `folder` |
| `title`, `artist`, `album` | current metadata (empty string, never NULL, when unknown) |
| `trackinfo` | **JSON document holding everything else** (below); the source of truth for the folder tree and the blob reference |
| `size` | always `0` here; the real size is `trackinfo.filesize` |
| `playcount` | play counter (0 here; nothing was played) |
| `extradata` | empty string here **(unverified** what fills it) |
| `created`, `createdby` | upload time and uploader |

`trackinfo` JSON fields seen (`v` is 1 throughout):

| Field | Meaning |
|---|---|
| `uuid` | same as the row's `uuid` |
| `parent` | UUID of the **containing folder**, `""` for the Library root. **The folder tree exists only here**; there is no parent column |
| `type` | `""` for files, `"folder"`, `"url"` (note: the column says `file` where the JSON says `""`) |
| `path` | files: blob name (SHA-256). URL entries: the URL itself. Folders: `""` |
| `filename` | URL entries only: the URL again |
| `title`, `artist`, `album` | mirror the columns; both are updated on edit |
| `track` | track number, when the file had one |
| `duration` | milliseconds |
| `filesize` | bytes |
| `codec` | `"-"` everywhere here (not analysed) |
| `thumbnail` | `cache/` file name, only with cover art |
| `sfx`, `volume` | the Tag-Editor's SFX flag (bool) and per-Track volume (int, stored as given: `150` and `-5` were accepted). Both are left out when unset; seen on a copy of the sandbox after setting them with `PATCH /bot/files/{id}` (2026-12-08). `sfx` can be set on URL entries too |
| `ext` | `true` on external-folder entries (see the black-box study, §5) |
| `SearchRef` | lowercase search string built from the **original** tags at upload; *not* refreshed when the title is edited, so it can disagree with `title` |
| `Ephemeral`, `DeleteAfter`, `Loop`, `DisableReconnect`, `RewrittenTo`, `Callback`, `Alias` | all false or empty here **(unverified** semantics) |

**Tag import is incomplete.** SinusBot read tags from ID3 (MP3), MP4 (M4A) and FLAC, but **not**
from Ogg Vorbis or Opus comments: those Tracks have empty `title`/`artist`. Since the blob keeps
the original tags, the importer can recover them by reading the blob's own tags, but must decide
which wins when SinusBot's metadata was edited (see "Importer notes").

Folder ordering: there is no position field for entries within a folder **(unverified** whether
the web UI sorts by name or by creation time).

### `playlists` and `playlists_files`

| `playlists` column | Meaning |
|---|---|
| `uuid`, `name` | Playlist id and name (unicode fine) |
| `source` | NULL for hand-made Playlists; expected to hold the origin URL for imported ones **(unverified)** |
| `created`, `createdby` | |

| `playlists_files` column | Meaning |
|---|---|
| `playlist` | Playlist UUID |
| `position` | **0-based** order |
| `file` | Library entry UUID |
| `url` | `track://<file uuid>` for entries pointing at the Library |
| `artist`, `title`, `album`, `trackinfo` | NULL for Library entries; presumably filled for entries that aren't in the Library, e.g. from an imported YouTube playlist **(unverified)** |

- Entries can point at a **Track or a URL entry** (both via `track://`).
- The **same Track can appear several times** in one Playlist.
- An empty Playlist has no `playlists_files` rows.

### `users`

| Column | Meaning |
|---|---|
| `uuid`, `name` | User id and login name (unique) |
| `salt`, `password` | 32-hex-char salt and 64-hex-char hash. The scheme matched **none** of the simple salted SHA-256 / HMAC / PBKDF2 variants we tried, so **passwords can't be migrated**: migrated Users must set a new one |
| `privileges` | the privilege bitmask (admin here: `0x7fffffff`, all bits) |
| `isadmin` | admin flag |
| `tsuid`, `tsgid` | binding to a TeamSpeak identity UID or server group id (empty here) |
| `groupid` | empty here **(unverified)** |
| `locked`, `passwordchanged`, `lastlogin`, `created…`, `lastchange…` | as named |

The privilege bits themselves are listed in the SinusBot feature inventory (#6); four are
unconfirmed and left to the black-box study.

### `instances`

One row per Instance; everything is in a `config` JSON. Fields worth migrating:

- `nick`, `name`, `backend` (`ts3` or `discord`; the default Instance here was created as
  `discord`), `serverHost`, `serverPort`, `serverPassword`, `serverChannel`,
  `serverChannelPassword`.
- **`identity`**: the bot's **TeamSpeak identity** (base64), plus `identityLevel`. Migrating it
  keeps the bot's TS UID, so server-side permissions, groups and channel rights carry over.
  **Sensitive**: treat it as a secret during import.
- Playback state: `volume`, `shuffle`, `repeat`, `currentPlaylist`, `currentPlaylistTrack`,
  `queue`, `recent`, `idleTrack`, `startupTrack`, `fadeTime`, `duckingEnabled`/`duckingVolume`.
- Chat: `commandPrefix`, `ignoreChatServer`/`Private`/`Channel`, `announce`/`announceString`,
  `channelCommander`.
- Per-Instance permission overrides: `userPrivileges` (empty map here).
- Scripts: `scriptSettings`, `scriptBlacklist`, `scriptWhitelist`; script state lives in
  `scriptdata`.

### Other tables

- `files`: an **empty legacy table** with the old Library shape; `storage_files` replaced it. An
  older SinusBot may still have data here **(unverified)**; the importer should check both.
- `rules` (per-Instance event rules), `scriptdata` (script key/value store), `clientcache` (seen
  TS clients), `licenses` (empty; licensing was removed in 1.0.2): all empty here.

## `global.sqlite`

Table `bots`: one row per bot with a `config` JSON of hosting limits (`limitSpace`, `limitFiles`,
`limitInstances`, …), flags (`locked`, `disallowDownload`, `disallowRegistration`) and counters.
Nothing Library-related.

## Importer notes

Facts the importer design (map: "Importer design") will need:

1. **Walk `storage_files`, not the disk.** The blob store has no names, no folders and fewer
   files than Tracks (dedup). Reconstruct folders from `trackinfo.parent`.
2. **Metadata precedence.** SinusBot's DB metadata may be edited (newer than the file's tags) or
   missing (Vorbis/Opus never imported). A sensible rule: DB value when non-empty, else the
   blob's own tags, else empty. `SearchRef` is a stale hint, not a source.
3. **Dedup is ours to decide.** Two SinusBot Tracks can share one blob. Keep two Tracks (faithful)
   or merge (cleaner); either way, don't copy the blob twice.
4. **Original filenames are gone.** Don't plan UI or matching around them.
5. **URL entries** carry only a title and a URL; YouTube URLs here were never downloaded.
6. **Users** migrate without passwords; carry over name, privileges, admin flag and TS bindings.
7. **Instance identities** are secrets that preserve the bot's TS UID.
8. **Version drift.** The bot DB here has `PRAGMA user_version = 8` (SinusBot logs "Updating
   database to v1 … v8" on first start). Check the real database's version and `.schema` first;
   fall back to the legacy `files` table if `storage_files` is empty.

## Not covered

- **External music folder** (`ExternalFileBase`): configured, but nothing was indexed, so how
  external files appear in `storage_files` is unknown. Handed to the black-box study (#16).
- **YouTube-downloaded Tracks** and **imported Playlists**: impossible offline, so their
  `trackinfo`, `extradata` and `playlists.source` shapes are unknown.
- **MySQL backend**: SinusBot can use MySQL instead of SQLite; not examined.
- **Multiple bots** in one install: not examined.
