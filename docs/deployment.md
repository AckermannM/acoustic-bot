# Deploying acoustic-bot

acoustic-bot ships as one Docker image, `ghcr.io/ackermannm/acoustic-bot`, for linux/amd64 and linux/arm64. It contains the Host with its web UI, an LGPL build of FFmpeg and yt-dlp from PyPI. The notices for all three are in `/usr/share/doc/acoustic-bot/` inside the image.

## With Compose behind Traefik

[`deploy/compose.yaml`](../deploy/compose.yaml) runs acoustic-bot behind an existing Traefik that has a `websecure` entrypoint and a `production` certificate resolver, on the external Docker network `traefik`:

```sh
cd deploy
ACOUSTIC_BOT_HOSTNAME=music.example.org docker compose up -d
```

The web UI is served at `https://music.example.org/`, and the API at `https://music.example.org/api/v1/`. `GET /api/v1/health` returns `{"status":"ok"}` once the database answers. The image's Docker health check (`acoustic-bot healthcheck`) calls that endpoint.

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

## Email

acoustic-bot sends email for invites, to confirm a User's address, and for password resets. An Owner sets up SMTP under **Host settings** in the web UI and can send a test mail from there. The `ACOUSTIC_BOT_SMTP_*` variables pre-fill those settings: they apply until an Owner saves their own, and again after an Owner removes them. The SMTP password an Owner saves is kept in the database, so encrypt the disk and backups (below).

Without SMTP, or without `ACOUSTIC_BOT_PUBLIC_URL`, the web UI hides its email features. Invites by link, reset links issued by a User manager and `!reset` in chat (which needs `ACOUSTIC_BOT_PUBLIC_URL`) work without email.

## State and backups

All state lives on the one data volume mounted at `/data`:

- `acoustic-bot.db`, an SQLite database in WAL mode, plus its `-wal` and `-shm` files. Migrations run on every start, and acoustic-bot refuses to start on a database written by a newer release. To roll back, restore a backup.
- `blobs/`, the Library's audio: opaque files named by the SHA-256 of their content, with no extension, titles or folders ([ADR-0002](adr/0002-third-party-terms-stance.md)). Titles and every other piece of metadata are in the database, so back up both together.
- `staging/`, uploads in progress. acoustic-bot empties it on start; it needn't be backed up.

Back up the whole volume, either with the container stopped or after `sqlite3 /data/acoustic-bot.db ".backup /backup/acoustic-bot.db"`. Only one acoustic-bot may use a volume at a time.

**Encrypt the disk and the backups.** acoustic-bot doesn't encrypt its data at rest ([ADR-0002](adr/0002-third-party-terms-stance.md)), so use disk or volume encryption on the machine that runs acoustic-bot (e.g. LUKS) and an encrypting backup tool (e.g. restic or Borg).

## Third-party terms

Some features sit against third-party terms (YouTube, Spotify, Deezer). acoustic-bot is self-hosted and non-commercial, and complying with those terms is the operator's responsibility. See [ADR-0002](adr/0002-third-party-terms-stance.md).
