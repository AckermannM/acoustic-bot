# Deploying acoustic-bot

acoustic-bot ships as one Docker image, `ghcr.io/ackermannm/acoustic-bot`, for linux/amd64 and linux/arm64. It contains the Host with its web UI, an LGPL build of FFmpeg, and yt-dlp from PyPI with its challenge solver scripts (`yt-dlp-ejs`) and Deno to run them. The notices are in `/usr/share/doc/acoustic-bot/` inside the image.

## With Compose behind Traefik

[`deploy/compose.yaml`](../deploy/compose.yaml) runs acoustic-bot behind an existing Traefik that has a `websecure` entrypoint and a `production` certificate resolver, on the external Docker network `traefik`:

```sh
cd deploy
ACOUSTIC_BOT_HOSTNAME=music.example.org docker compose up -d
```

The web UI is served at `https://music.example.org/`, and the API at `https://music.example.org/api/v1/`. `GET /api/v1/health` returns `{"status":"ok"}` once the database answers. The image's Docker health check (`acoustic-bot healthcheck`) calls that endpoint.

## Versions and image tags

acoustic-bot is in beta: every release is `X.Y.Z-beta.N`, listed with its notes under [Releases](https://github.com/AckermannM/acoustic-bot/releases) and in [CHANGELOG.md](../CHANGELOG.md). The image has these tags:

| Tag | What it is |
|---|---|
| `0.1.0-beta.2` | Exactly that release. The Compose example pins one; this is what to run. |
| `beta` | The newest beta. |
| `latest` | Until 1.0, the newest release, like `beta`. From 1.0, the newest plain release. |
| `main` | An unreleased build of `main`, for trying out what comes next. No promises. |

`acoustic-bot version` and **About** in the web UI (`/api/v1/about`) show the version that runs. Run the same version on the Host and on every Egress ([egress.md](egress.md)).

What this beta promises: database migrations only go forward, so a Host started on `0.1.0-beta.1` or later keeps its data through every later release. `/api/v1` and the [Companion App API](companion-app-api.md) may still change before 1.0; the release notes call out every change.

## Upgrading and rolling back

To upgrade:

1. Read the release notes of every release since yours.
2. Back up the data volume (see [State and backups](#state-and-backups)).
3. Change the tag in `compose.yaml` to the new version.
4. Pull and restart:

   ```sh
   docker compose pull
   docker compose up -d
   ```

   Migrations run when the Host starts.
5. Upgrade your Egresses to the same version.

To roll back, stop the Host, restore the backup you took before upgrading, set the old tag again and start it. A Host doesn't start on a database a newer release has migrated, so the old version needs the backup, not the upgraded volume.

## First start: the Owner

A fresh Host has no Users. **The first person to open the web UI becomes the Owner**, which holds every Permission. After that there is no open sign-up. So open the web UI yourself right after the first start, before you publish the hostname anywhere.

Sign-in sessions last 30 days. The session cookie is marked `Secure` when the request came in over HTTPS, which acoustic-bot detects through Traefik's `X-Forwarded-Proto` header.

## Configuration

Configuration comes from environment variables. You can also set any of them as `<NAME>_FILE`, pointing at a file that holds the value, which is how Docker and Compose secrets are mounted. Setting both `<NAME>` and `<NAME>_FILE` is an error.

| Variable | Default | Meaning |
|---|---|---|
| `ACOUSTIC_BOT_LISTEN` | `:8080` | Address the HTTP server listens on. |
| `ACOUSTIC_BOT_DATA_DIR` | `/data` | The data volume. All state lives here. |
| `ACOUSTIC_BOT_SOURCE_URL` | `https://github.com/AckermannM/acoustic-bot` | The source-code link shown in the web UI. AGPL-3.0 §13: **if you run modified code, point this at your modified source.** |
| `ACOUSTIC_BOT_PUBLIC_URL` | none | The web UI's address, such as `https://music.example.org`. Links sent by email and by `!reset` in chat start with it; without it, email and those links are off. |
| `ACOUSTIC_BOT_SMTP_HOST` | none | Pre-fills the SMTP settings (below). |
| `ACOUSTIC_BOT_SMTP_PORT` | `587`, or `465` for `tls` | |
| `ACOUSTIC_BOT_SMTP_SECURITY` | `starttls` | `starttls` or `tls` (implicit TLS). There is no plaintext option. |
| `ACOUSTIC_BOT_SMTP_USERNAME` | none | |
| `ACOUSTIC_BOT_SMTP_PASSWORD` | none | Best set as `ACOUSTIC_BOT_SMTP_PASSWORD_FILE`. |
| `ACOUSTIC_BOT_SMTP_FROM` | none | The sender, such as `acoustic-bot <bot@example.org>`. |
| `ACOUSTIC_BOT_PASSWORD_RESET_ENABLED` | none | Forces the password reset by email Feature switch (below): `true` or `false`, in any case. |
| `ACOUSTIC_BOT_EGRESS_ENABLED` | none | Forces the Egresses Feature switch (below): `true` or `false`, in any case. |
| `ACOUSTIC_BOT_STREAMING_ENABLED` | none | Forces the streaming links Feature switch (below): `true` or `false`, in any case. |
| `ACOUSTIC_BOT_DOWNLOADS_ENABLED` | none | Forces the downloading links Feature switch (below): `true` or `false`, in any case. |
| `ACOUSTIC_BOT_SOUNDBOARD_ENABLED` | none | Forces the soundboard Feature switch (below): `true` or `false`, in any case. |
| `ACOUSTIC_BOT_COMPANION_APPS_ENABLED` | none | Forces the Companion Apps Feature switch (below): `true` or `false`, in any case. |

## Feature switches

Optional features each have a **Feature switch** that turns them off for everyone, Owners included. Anyone with *edit Host settings* turns them on and off on the **Features** card under **Host settings**, and each change goes to the activity log. They are all on unless turned off.

Each switch has a variable, `ACOUSTIC_BOT_<FEATURE>_ENABLED`, that forces it over the web UI. It takes only `true` or `false`, in any letter case; any other value stops the Host from starting. Unset or empty leaves the switch to the web UI. A forced switch shows locked on the Features card with its variable's name, and the choice saved in the web UI applies again once the variable is gone. The server log names each forced switch at startup.

A switch only allows a feature: one that is on still needs its setup, and the Features card says what is missing. A switch forced on without its setup is a **Host problem**: the server log warns once when it starts (at startup, or when an Owner clears a setting it needs), and the **Health** card, first under Host settings, lists it with a link to the card that fixes it until it is fixed.

A yt-dlp in use that can't solve YouTube's JavaScript challenges, as it has no JavaScript runtime or no challenge solver scripts matching its version, is a Host problem too, while *Streaming links* or *Downloading links* is on; it links to the yt-dlp card. The Host looks when it starts and after each yt-dlp update. See [yt-dlp updates](#yt-dlp-updates).

| Switch | Variable | Off means |
|---|---|---|
| Password reset by email | `ACOUSTIC_BOT_PASSWORD_RESET_ENABLED` | The sign-in form offers no reset by email, and reset links already sent by email wait until it is back on. Reset links a User manager issues, `!reset` in chat and invites keep working. |
| Egresses | `ACOUSTIC_BOT_EGRESS_ENABLED` | The web UI shows no Egresses and the Egress API answers `409`. Downloads, Streams and the yt-dlp update check go direct from the Host at once; one already under way through an Egress may finish. Paired Egresses, their shares and the update check's Egress are kept for when it is back on. An Egress that connects meanwhile is turned away and keeps trying. |
| Streaming links | `ACOUSTIC_BOT_STREAMING_ENABLED` | The web UI offers no **Play** for a link, the streams API answers `409` and `!ytstream` and `!qytstream` reply with the reason. A Stream that plays plays to its end; Streams waiting in any Queue are removed, when it is switched off and when the Host starts with it off. Saving the Stream that plays to the Library, Library Tracks and Stations are not affected. The yt-dlp card stays, so it can be set up first. Forced on while yt-dlp doesn't run is a Host problem. |
| Downloading links | `ACOUSTIC_BOT_DOWNLOADS_ENABLED` | Nobody saves links to the Library with yt-dlp: the web UI hides Play & save, saving the Stream that plays and a Playlist's Refresh, the API answers `409`, and `!yt` and `!qyt` in chat answer why. A download under way finishes its current item and starts no more, saving what it has. Uploads, the SinusBot import, Stations and Tracks already in the Library keep working. Forced on while yt-dlp doesn't run, it is a Host problem fixed on the yt-dlp card. |
| Soundboard | `ACOUSTIC_BOT_SOUNDBOARD_ENABLED` | The web UI hides the Sounds page and the Sounds API answers `409`. Sounds and their audio are kept for when it is back on, and the SinusBot import still brings SFX Tracks in as Sounds. It needs no setup. |
| Companion Apps | `ACOUSTIC_BOT_COMPANION_APPS_ENABLED` | The web UI hides **My apps**, personal tokens can't be created, and every API request that carries a token answers `409` with the reason instead of `401`, so apps keep their pairing and try again later. Grants are kept for when it is back on. Signed-in requests from the web UI are not affected. It needs no setup. See [Companion App API](companion-app-api.md). |

## Email

acoustic-bot sends email for invites, to confirm a User's address, and for password resets while their Feature switch is on. An Owner sets up SMTP under **Host settings** in the web UI and can send a test mail from there. The `ACOUSTIC_BOT_SMTP_*` variables pre-fill those settings: they apply until an Owner saves their own, and again after an Owner removes them. The SMTP password an Owner saves is kept in the database, so encrypt the disk and backups (below).

Without SMTP, or without `ACOUSTIC_BOT_PUBLIC_URL`, the web UI hides its email features. Invites by link, reset links issued by a User manager and `!reset` in chat (which needs `ACOUSTIC_BOT_PUBLIC_URL`) work without email.

## State and backups

All state lives on the one data volume mounted at `/data`:

- `acoustic-bot.db`, an SQLite database in WAL mode, plus its `-wal` and `-shm` files. It holds secrets, such as the bot tokens of Fluxer Instances. Migrations run on every start, and acoustic-bot refuses to start on a database written by a newer release. To roll back, restore a backup ([above](#upgrading-and-rolling-back)).
- `blobs/`, the Library's audio: opaque files named by the SHA-256 of their content, with no extension, titles or folders ([ADR-0002](adr/0002-third-party-terms-stance.md)). Titles and every other piece of metadata are in the database, so back up both together.
- `staging/`, uploads in progress, and `downloads/`, links being saved to the Library. acoustic-bot empties both on start; they needn't be backed up.
- `stream-cache/`, the audio of links played as Streams, kept a while outside the Library. It needn't be backed up.
- `cookies/`, the YouTube cookies an Owner may set (below), if any. They are kept out of the database so that its backups and exports never hold them.

Back up the whole volume, either with the container stopped or after `sqlite3 /data/acoustic-bot.db ".backup /backup/acoustic-bot.db"`. Only one acoustic-bot may use a volume at a time.

**Encrypt the disk and the backups.** acoustic-bot doesn't encrypt its data at rest ([ADR-0002](adr/0002-third-party-terms-stance.md)), so use disk or volume encryption on the machine that runs acoustic-bot (e.g. LUKS) and an encrypting backup tool (e.g. restic or Borg).

## Exporting everything

To keep a copy you can read without acoustic-bot, or to leave it, an Owner exports the Host from its command line. It is the only way audio leaves acoustic-bot other than into a voice channel: the web UI and the API have no downloads ([ADR-0002](adr/0002-third-party-terms-stance.md)).

```sh
mkdir -p /srv/acoustic-bot-export && chown 10001:10001 /srv/acoustic-bot-export
docker compose run --rm -v /srv/acoustic-bot-export:/export acoustic-bot \
  export --out /export/2026-12-08
```

The folder named by `--out` must not exist yet or be empty. The export can run while the Host runs. It writes:

- `library/`, every Track as an ordinary audio file named `Artist - Title.ext` (or `Title.ext` without an artist) in the Library's folders. The extension comes from the file's content. Characters that some file systems refuse become `_`, and a name taken twice in a folder gets ` (2)`, ` (3)`...
- `sounds/`, every Sound, named after it.
- `manifest.json`, listing the folders, Tracks, Sounds, Stations and Playlists with their metadata, each Track and Sound with its file and SHA-256. Playlists list their Tracks by ID, in order. A Track or Sound whose audio is missing from `blobs/` is listed with `"missing": true` and no file, and the command names it.
- `acoustic-bot.db`, a copy of the database, which any SQLite tool opens. It holds no secrets: no passwords or password hashes, no sign-in, invite, reset or pairing tokens, no Egress credentials, no SMTP password, and no Voice server or channel passwords, and no Instance identities or bot tokens. So it is no backup to restore: nobody could sign in to it. To back up the Host, back up the volume (above).

YouTube cookies are never exported. The export holds the Library's audio in the clear: keep it on an encrypted disk too.

## Fluxer Instances

An Instance can also connect to a community on a Fluxer installation. [fluxer.md](fluxer.md) explains how to set one up; this section is about the network. It needs nothing in the Compose file: the Host only makes outgoing connections.

The Host must be able to reach:

| What | Where | For |
|---|---|---|
| Fluxer's web address | the address you open Fluxer at, normally port 443 on TCP | Signing in, chat, and setting up voice. The Host asks the installation for the addresses of its API and gateway, so those must be reachable too if they are elsewhere. |
| Fluxer's media server (Fluxer calls it a voice server) | port 7882 on UDP, and 7881 on TCP | The sound itself, which goes past any reverse proxy or tunnel in front of Fluxer. |

The voice ports are [Fluxer's defaults](https://docs.fluxer.com/operator/voice-servers/#ports-and-firewalls). An installation with more media servers, or other settings, uses other ports and addresses; ask whoever runs it. The Host has to trust the installation's certificate. An installation without HTTPS works only if you type `http://` before its address.

**Not tested yet:**

- acoustic-bot on the same server as Fluxer. It should then use the same public address and ports as from anywhere else, so the server must be able to reach itself there, also from inside the container.
- A network that blocks UDP, or voice through a TURN server.

What tests against a real installation showed:

- **A move interrupts the music** for about a second, since the bot has to join the new channel's voice room. It then goes on where it was. The Host's log has one warning, "couldn't send audio; holding it", for each.
- **A small crackle** can be heard when the music is cut off or starts again.
- **The bot can't always tell a kick from a failure.** Fluxer reports both the same way. The bot goes by the state of its voice connection, so someone who disconnects it while that connection is failing may see it come back. Disconnect the Instance in the web UI then.

## Moving from SinusBot

acoustic-bot can import a SinusBot Library (folders, Tracks, URL entries, Playlists, SFX Tracks and the external music folder) from a **copy** of SinusBot's data directory. It never writes to that copy, and it reads only SinusBot's SQLite backend.

### Make a copy

A copy made with `sqlite3 .backup` is safe while SinusBot runs: it is a consistent snapshot of each database even if SinusBot writes during the copy. Copy the rest of the data directory as it is; audio blobs never change once written. With SinusBot's data in `/opt/sinusbot/data`:

```sh
mkdir -p /srv/sinusbot-copy/data/db
for db in /opt/sinusbot/data/db/*.sqlite; do
  sqlite3 "$db" ".backup /srv/sinusbot-copy/data/db/$(basename "$db")"
done
cp -a /opt/sinusbot/data/store /opt/sinusbot/data/cache /srv/sinusbot-copy/data/
cp /opt/sinusbot/config.ini /srv/sinusbot-copy/
```

If SinusBot has an external music folder (`ExternalFileBase` in `config.ini`), copy it too, e.g. `cp -a /opt/sinusbot/external /srv/sinusbot-copy/`, and pass it with `--external /sinusbot/external` below.

Don't copy the `.sqlite` files with `cp` while SinusBot runs: a database caught mid-write can be inconsistent.

### Check the copy

`--check` tells you whether the copy's database matches the schema acoustic-bot's importer was built against (SinusBot 1.1f, database version 8), without changing anything:

```sh
docker compose run --rm -v /srv/sinusbot-copy:/sinusbot:ro acoustic-bot \
  import sinusbot --check --data /sinusbot/data --config /sinusbot/config.ini
```

It prints the backend, the database's `user_version`, every table with its row count, and any drift from the observed schema: missing or extra tables and columns, changed column types, another `user_version`, rows in the legacy `files` table, or database settings in `config.ini` that suggest a MySQL backend. It exits with status 1 when it found drift. If it reports drift, please open an issue with its output before importing.

### Import

Set up the Host's first Owner in the web UI first: everything the import adds belongs to the Owner who runs it. Then stop the Host, import, and start it again (the running Host would not see the new Tracks in search until it restarts):

```sh
docker compose stop acoustic-bot
docker compose run --rm -v /srv/sinusbot-copy:/sinusbot:ro acoustic-bot \
  import sinusbot --data /sinusbot/data --config /sinusbot/config.ini --dry-run
docker compose run --rm -v /srv/sinusbot-copy:/sinusbot:ro acoustic-bot \
  import sinusbot --data /sinusbot/data --config /sinusbot/config.ini
docker compose start acoustic-bot
```

- `--dry-run` reports everything the import would do and changes nothing.
- `--owner <username>` names the Owner who imports, if the Host has several.
- `--external <path>` is the copy of SinusBot's external music folder. Its folders and files are copied in as ordinary folders and Tracks (acoustic-bot has no external folder). Without it they are skipped and reported.
- It imports the folders and Tracks. Each field of a Track's metadata comes from SinusBot's database when it has a value there, else from the file's own tags (this recovers the tags of Ogg Vorbis and Opus files, which SinusBot never read). Play counts carry over. Two SinusBot Tracks on the same file stay two Tracks sharing one stored file.
- Every file is re-hashed: a file whose SHA-256 isn't its name in SinusBot's `store/` is reported and its Track skipped.
- URL entries become **Stations**, except YouTube links: acoustic-bot plays those as Streams, so the report lists them for you to save to the Library later.
- **Playlists** keep their order and repeated Tracks. Playlists here hold only Tracks, so entries that are Stations, YouTube links or SFX Tracks are left out, as are dangling references to entries SinusBot no longer has; the report lists each one.
- **SFX Tracks** become **Sounds** with their volume. They become playable with the soundboard.

**Re-run it right before you switch over** to catch up with what was added to SinusBot meanwhile. A re-run adds what is new and updates what changed in SinusBot, unless someone edited it in acoustic-bot since the last import. It never deletes anything, and it doesn't bring back what was deleted in acoustic-bot.

Every run, dry runs included, prints a summary and saves a full report as Markdown and JSON in `import-reports/` on the data volume. Owners can see the last one in the web UI under *Administration → SinusBot import*. The activity log lists every folder, Track, Station, Sound and Playlist an import added or updated, as imported from SinusBot by the importing Owner.

### The new bot has a new TeamSpeak identity

acoustic-bot doesn't import SinusBot's Instances or their TeamSpeak identities: every Instance gets a fresh identity, so **the new bot has a new TS UID**. The server groups, channel permissions and other rights your SinusBot had on the TeamSpeak server don't carry over; grant them to the new bot by hand on the TeamSpeak server.

## Residential Egress

yt-dlp traffic leaves through an Egress on a home network, which dials in over the same HTTPS address; the Host needs no extra port. See [Running an Egress](egress.md).

## yt-dlp updates

The image pins a yt-dlp version, but YouTube changes faster than images are rebuilt. Once a day (first a few minutes after start) the Host installs the latest yt-dlp from PyPI into a new venv in `yt-dlp/` on the data volume, checks it with a short extraction and only then switches to it; if the check fails, the previous version stays in use. The version in use and the one before are kept; until the first update, the image's yt-dlp is in use.

YouTube makes yt-dlp solve JavaScript challenges before it hands out the media; without solving them, some downloads fail with `HTTP Error 403: Forbidden`. So the image has Deno, which yt-dlp finds on the `PATH` and runs YouTube's code in, sandboxed, and yt-dlp's challenge solver scripts (`yt-dlp-ejs`) from PyPI. The scripts must match yt-dlp, so each update installs exactly the version the new yt-dlp names, and nothing else. The check fails, and the previous version stays in use, if the new yt-dlp finds no JavaScript runtime, has no solver scripts or can't solve a challenge; the update's message says which. Deno is updated only with the image: if a new yt-dlp needs a newer one, its updates fail the check until the image is updated.

If the yt-dlp in use has no JavaScript runtime or no solver scripts matching its version, such as one a Host updated to before updates installed the scripts, the next update reinstalls it even when no newer version is out, and switches to it once it passes the check. Until then the Health card lists it as a Host problem.

Owners set it under *Administration → Host settings → yt-dlp updates*, which also shows the version in use and how the last update went:

- **Channel:** `stable` by default; `nightly` gets fixes sooner but is less tested.
- **Check through:** the Egress the check runs through. On a Host with no Egress paired it runs direct. With Egresses paired but none picked, or with the picked one offline or paused, the update is skipped and shown as *not tested*, and is tried again an hour later.

## YouTube cookies

yt-dlp can send YouTube cookies with every download, which gets past some of YouTube's checks. They are optional and off by default. Owners paste them, in the Netscape `cookies.txt` format, under *Administration → Host settings → YouTube cookies*; once saved they are never shown again, only replaced or removed. **Use a throwaway account only: it can be banned.** acoustic-bot never asks for anyone's own Google login. How to export cookies, and about PO tokens, is in yt-dlp's wiki: [passing cookies](https://github.com/yt-dlp/yt-dlp/wiki/FAQ#how-do-i-pass-cookies-to-yt-dlp), [exporting YouTube cookies](https://github.com/yt-dlp/yt-dlp/wiki/Extractors#exporting-youtube-cookies) and [the PO token guide](https://github.com/yt-dlp/yt-dlp/wiki/PO-Token-Guide). acoustic-bot ships no cookies or tokens of its own.

## Third-party terms

Some features sit against third-party terms (YouTube, Spotify, Deezer). acoustic-bot is self-hosted and non-commercial, and complying with those terms is the operator's responsibility. See [ADR-0002](adr/0002-third-party-terms-stance.md).
