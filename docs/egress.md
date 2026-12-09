# Running an Egress

YouTube bot-checks datacenter addresses, so acoustic-bot sends its yt-dlp traffic out through an **Egress**: a small program on a home network that carries the downloads out through that connection ([PRD 3.2](prd/v1.md#32-residential-egress)). This page is for whoever runs one at home.

- It only **dials out**: one WebSocket over TLS to the Host's normal HTTPS address, through Traefik, multiplexed with yamux. No port forwarding at home and no extra port on the Host.
- On the Host, yt-dlp reaches it through a SOCKS5 proxy bound to `127.0.0.1` only.
- It **never connects into your home network**. Private, LAN and link-local destinations are always refused, checked after DNS resolution: RFC 1918, `100.64.0.0/10`, loopback, `169.254.0.0/16`, IPv6 unique-local (`fc00::/7`) and link-local (`fe80::/10`), multicast and other non-public ranges.
- It only reaches **allowed domains**: YouTube (`youtube.com`, `youtu.be`, `youtube-nocookie.com`, `googlevideo.com`, `ytimg.com`, `ggpht.com`) and SoundCloud (`soundcloud.com`, `sndcdn.com`), each with every name under it. You can add more.
- Both rules are decided by the Egress, from its own environment. The Host can't change them.

It ships as `ghcr.io/ackermannm/acoustic-bot-egress` for linux/amd64 and linux/arm64: one static binary on a distroless base, AGPL-3.0-or-later like the rest of acoustic-bot. Each [release](https://github.com/AckermannM/acoustic-bot/releases) also has the binary on its own. It needs very little: a few MB of RAM and no disk beyond its credential.

## Versions

**Run the same version as the Host.** The Egress is released with the Host under one version, and the image has the same tags: the exact version, such as `0.1.0-beta.1` (pin this one), `beta` for the newest beta, `latest` (until 1.0 the newest release, from 1.0 the newest plain one) and `main` for unreleased builds ([deployment.md](deployment.md#versions-and-image-tags)). The Host's version is under **About** in its web UI; `acoustic-bot-egress version` prints the Egress's.

To upgrade, change the tag (or replace the binary) to the Host's new version and restart the Egress. It keeps its credential.

## Pairing

1. In the web UI, open **Egresses** and click **Add egress** (this needs the *Pair an egress* Permission). It shows a one-time pairing token, valid for an hour, and a ready `docker run` command with the image of the Host's own version (`main` on an unreleased Host).
2. Start the Egress at home with `ACOUSTIC_URL` set to the Host's address and `ACOUSTIC_PAIRING_TOKEN` to the token, as below.
3. The Egress swaps the token for a long-lived credential and keeps it in its data volume (`credential.json`, mode 0600). The token can't be used again. The web UI shows the Egress as connected.
4. Click **Test**: the Host runs a short yt-dlp extraction through the Egress and shows what it found.

The Egresses page also shows when each Egress was last seen and how much traffic it carried. **Revoke** disconnects it for good: its credential stops working, and the Egress stops with exit status 3. To use it again, delete its data volume (or `credential.json`) and pair it with a new token.

An Egress belongs to the User who paired it. Owners see, pause and revoke every Egress, but test, share and use only their own and those shared with them.

## Sharing and abuse controls

Under **Sharing and usage** on the Egresses page, the owner shares an Egress with individual Users by username, never with Roles or Guests. Each share can have a quota: at most so many downloads, or so many MB, a day (the last 24 hours). Without one it is unlimited. Sharing with the same User again changes their quota, and **Revoke** ends the share.

**Pause** stops an Egress from carrying new downloads without disconnecting it; **Resume** lets it carry them again. Downloads under way finish either way.

The usage log beside the shares lists each download through the Egress for the last 30 days: who asked for it, the link, when, and how much traffic it carried. The owner and the Host's Owners can read it. Pairing, pausing, resuming, revoking and every share change also go into the activity log.

## Which Egress a download uses

- A download uses a connected Egress of the User who asked for it, else a connected one shared with them. A download nobody asked for just then, such as a re-download, uses the Egresses of whoever first asked for the item.
- A User with no Egress and none shared with them is refused with "no egress available to you". On a Host with no Egress paired at all, downloads go direct.
- While the Host's **Egresses** Feature switch is off ([deployment](deployment.md#feature-switches)), every download goes direct and no Egress is used, even one paired and connected. Pairings and shares are kept, and an Egress started meanwhile waits and connects once the switch is back on.
- If none of their Egresses is connected (or all are paused), the download waits up to 10 minutes for one, then fails. It never goes direct and never through someone else's Egress.
- Guests and Voice identities not linked to a User can't start downloads. They can still play what is in the Library.
- Saving a link to the Library (`!yt`, `!qyt`, or **Play & save** on the Queue page) downloads through an Egress of whoever asked, each item of a playlist link on its own. A Playlist's **Refresh** goes through the Egresses of whoever clicked it. Saving the Stream that plays (**Save to Library**) downloads nothing while its audio is in the Stream cache.
- Playing a link as a Stream (`!ytstream`, `!qytstream`, or **Play** on the Queue page) downloads too: looking the link up and fetching its audio go through an Egress of whoever asked, and each item of a playlist link is fetched, and counted, on its own, when it comes up next. A live stream goes through the Egress for as long as it plays.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `ACOUSTIC_URL` | (required) | The Host's address, e.g. `https://music.example.org`. Must be `https://`; plain `http://` is accepted only for `localhost`. |
| `ACOUSTIC_PAIRING_TOKEN` | | The token from **Add egress**. Needed only until the Egress has a credential; it is ignored afterwards and can be removed. |
| `ACOUSTIC_EGRESS_DATA_DIR` | `/data` | Where the credential is kept. |
| `ACOUSTIC_EGRESS_ALLOW` | | More domains to allow, comma-separated, e.g. `bandcamp.com,bcbits.com`. Each covers every name under it. |

## With Docker

On any machine at home with Docker (a Raspberry Pi will do):

```sh
docker run -d --name acoustic-bot-egress --restart unless-stopped \
  -e ACOUSTIC_URL=https://music.example.org \
  -e ACOUSTIC_PAIRING_TOKEN=<token> \
  -v acoustic-bot-egress:/data \
  ghcr.io/ackermannm/acoustic-bot-egress:0.1.0-beta.1
docker logs -f acoustic-bot-egress
```

Use the Host's version in place of `0.1.0-beta.1`. Or with Compose, using [`deploy/egress/compose.yaml`](../deploy/egress/compose.yaml), which pins a version too:

```sh
cd deploy/egress
ACOUSTIC_URL=https://music.example.org ACOUSTIC_PAIRING_TOKEN=<token> docker compose up -d
```

Keep the volume: it holds the credential. Without it, the Egress must be paired again.

### In a Proxmox VM

Create a small Debian or Ubuntu VM (1 vCPU, 512 MB RAM, a few GB of disk), give it a network interface on your LAN with internet access, [install Docker Engine](https://docs.docker.com/engine/install/debian/) and run the command above. Nothing else is needed: no port forwarding, no static IP.

### In a Proxmox LXC

Docker runs in an unprivileged LXC container once nesting is on. Create a Debian container, then on the Proxmox host:

```sh
pct set <vmid> --features nesting=1,keyctl=1
pct reboot <vmid>
```

Inside the container, install Docker Engine and run the command above. If you'd rather not run Docker in an LXC, run the plain binary with systemd instead, as below. It needs no nesting.

## As a plain binary with systemd

Download the binary for your architecture (`amd64` or `arm64`) from the release of the Host's version and check it against the release's `SHA256SUMS`:

```sh
version=0.1.0-beta.1 arch=amd64
base=https://github.com/AckermannM/acoustic-bot/releases/download/v$version
curl -fLO "$base/acoustic-bot-egress-linux-$arch" -fLO "$base/SHA256SUMS"
sha256sum --check --ignore-missing SHA256SUMS
sudo install -m 0755 "acoustic-bot-egress-linux-$arch" /usr/local/bin/acoustic-bot-egress
acoustic-bot-egress version
```

Or build it from source at that release's tag (Go 1.27 or later):

```sh
CGO_ENABLED=0 go install github.com/AckermannM/acoustic-bot/cmd/acoustic-bot-egress@v0.1.0-beta.1
sudo install -m 0755 ~/go/bin/acoustic-bot-egress /usr/local/bin/
```

Then install the unit from [`deploy/egress/acoustic-bot-egress.service`](../deploy/egress/acoustic-bot-egress.service) and its settings:

```sh
sudo install -m 0644 deploy/egress/acoustic-bot-egress.service /etc/systemd/system/
sudo install -m 0600 /dev/null /etc/acoustic-bot-egress.env
sudoedit /etc/acoustic-bot-egress.env   # ACOUSTIC_URL=... and ACOUSTIC_PAIRING_TOKEN=...
sudo systemctl daemon-reload
sudo systemctl enable --now acoustic-bot-egress
journalctl -u acoustic-bot-egress -f
```

The unit runs it as a dynamic user with a hardened sandbox, keeps the credential in `/var/lib/acoustic-bot-egress` (`/var/lib/private/acoustic-bot-egress` on disk), and restarts it on failure, but not after a revoke or a refused token (exit status 3).

## On the Host

Nothing to set up. The Host's [Compose example](../deploy/compose.yaml) already routes the Egress's WebSocket (`/api/v1/egress/tunnel`) and its pairing call (`/api/v1/egress/pair`) through Traefik with the web UI, and the SOCKS5 proxy listens on a free port on `127.0.0.1` inside the container.
