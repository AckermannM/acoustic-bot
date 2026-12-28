# Releasing

Pushing a version tag releases. The tag is the version's only source: there is no VERSION file.

## Versions

- [SemVer](https://semver.org/). Every 0.x release is a beta, `vX.Y.Z-beta.N`, and each PRD phase shipped bumps the minor. 1.0.0 needs PRD v1 complete *and* proven; it doesn't follow by itself. Plain versions, `vX.Y.Z`, start at 1.0.0.
- One version for everything: the Host, the Egress and the Stream Deck plugin. The binaries get it through `-ldflags "-X main.version=…"` (the `VERSION` build argument of both Dockerfiles), so `acoustic-bot version`, `/api/v1/about` and `acoustic-bot-egress version` report it. The plugin build stamps it into the packed manifest, which takes four parts: `X.Y.Z-beta.N` becomes `X.Y.Z.N`, and a plain `X.Y.Z` becomes `X.Y.Z.1000`, so it sorts after its betas. The `0.1.0.0` in the repo's manifest is a placeholder. N runs from 1 to 999.

## What a tag does

The [Image and release workflow](../.github/workflows/image.yml) runs on every `v*` tag. Before it builds or publishes anything, it refuses the tag unless:

1. it is `vMAJOR.MINOR.PATCH`, with an optional `-beta.N`;
2. the tagged commit is on `main`;
3. `CHANGELOG.md` has a section for the version;
4. `deploy/compose.yaml` and `deploy/egress/compose.yaml` pin exactly that version.

Checks 1, 3 and 4 are [`scripts/release.mjs`](../scripts/release.mjs). Its tests run with the Stream Deck plugin's (`pnpm run check` in `stream-deck/`), and CI checks on every pull request that the Compose files pin one version that has a changelog section. Then the workflow:

- builds both images for linux/amd64 and linux/arm64 with the version and smoke-tests them, builds the Stream Deck plugin and the standalone Egress binaries, and checks that each reports the version;
- publishes `ghcr.io/ackermannm/acoustic-bot` and `ghcr.io/ackermannm/acoustic-bot-egress` tagged with the exact version without the `v` (`0.1.0-beta.1`), plus `beta` and `latest`. Until 1.0 both follow the newest release. From 1.0, `latest` follows the newest plain release, along with `1` and `1.0`, and `beta` the newest beta;
- creates a GitHub Release, a **Pre-release** for a beta, whose notes are the version's changelog section. Attached: `io.github.ackermannm.acoustic-bot.streamDeckPlugin`, `acoustic-bot-egress-linux-amd64`, `acoustic-bot-egress-linux-arm64` and `SHA256SUMS`.

Between releases, running the workflow by hand on `main` still publishes `:main` and `:sha-<commit>`.

## Checklist

1. **CI is green on `main`.**
2. **A release-prep pull request** that moves the changelog's Unreleased entries into a new section, `## [X.Y.Z-beta.N] - YYYY-MM-DD`, and sets the exact version in both Compose files. The section is the release notes: write any change to `/api/v1` or the Companion App contract into it, and use absolute links, since relative ones break on the release page.
3. **The plugin smoke test** in [`stream-deck/README.md`](../stream-deck/README.md#smoke-test-before-a-release), with the plugin from that commit's CI run.
4. **Deploy that commit's `:main` to our Host**, after backing up the data volume ([deployment.md](deployment.md#upgrading-and-rolling-back)). Run the workflow by hand on `main` to publish it.
5. **The [Fluxer audio check](#fluxer-audio-check)** on that Host, if the release touches the Fluxer adapter or its libraries.
6. **Push an annotated tag** on that commit:

   ```sh
   git switch main && git pull
   git tag -a vX.Y.Z-beta.N -m "acoustic-bot X.Y.Z-beta.N"
   git push origin vX.Y.Z-beta.N
   ```

If the workflow refuses the tag, nothing was published: delete the tag (`git push origin :refs/tags/vX.Y.Z-beta.N` and `git tag -d vX.Y.Z-beta.N`), fix the cause on `main` and tag again.

## Fluxer audio check

Automated tests don't cover live sound on Fluxer. Before a release that touches the Fluxer adapter (`internal/fluxer`) or its libraries (`fluxer-go`, LiveKit's SDK), go through this on a real installation, with the build that is to be released. You need two people in voice, a Fluxer Instance [set up](fluxer.md) with a music channel at 128 kbit/s and a second voice channel, and a few Tracks of 3 minutes or more. Tell the others in the community first.

Sound:

1. Connect the Instance and play a Track you know, with headphones. It plays for at least 3 minutes without a break, clean, and in stereo.
2. While it plays, set the channel's voice quality to 64 kbps and back to 128. The music goes on both times without a break.
3. Pause for a minute and resume, seek, skip, and play a Sound over the music. All of it is heard as on TeamSpeak.
4. Play music on a TeamSpeak Instance of the same Host at the same time, for a few minutes. Neither stutters.

Moving, kicks and failures, each while a Track plays:

5. Move the Instance from the web UI. The music goes on where it was after about a second, and the web UI shows the new channel.
6. Drag the bot to the other channel in Fluxer. The same happens.
7. **Drag it to the other channel and straight back, as fast as you can.** The bot ends up in the channel you dropped it in last, is heard there, and is listed only once.
8. Use **Disconnect device** on it, with *Return after a server kick* off: it stays away, and the web UI says a moderator disconnected it. With the setting on, it comes back.
9. Cut the Host's connection to Fluxer for about 30 seconds. The bot comes back by itself, and the music goes on.
10. Restart the Host. The bot comes back to its channel, and is listed only once. If you can, restart Fluxer too: the bot comes back.
11. Disconnect the Instance. The bot leaves the channel at once.

Permissions, each while a Track plays:

12. Take *Speak* away from the bot's role: it goes silent, and the Instance page says why. Give it back: the music is heard again without connecting anew. Do the same by muting the bot as a moderator.
13. Take *Connect to voice* away in the second channel: **Move** marks that channel unavailable. Give it back.
14. Take *Change own nickname* away and change the Instance's nickname: the page says why the bot has another name. Give it back: the bot takes the new nickname.

People and Instance behaviours:

15. With *Volume while others talk* below 100 %, the other person talks: the music gets quieter within about half a second, and louder again when they stop. It doesn't while they are muted, or while another bot plays.
16. Set *When alone in its channel* to mute, then to stop. Both leave: it does so. One comes back: it plays on. With only another bot there it counts as alone.
17. Set *Follow me* to your user ID and change channel: the bot follows. Clear it.
18. Switch on *Remember the last channel*, drag the bot, then disconnect and connect it: it joins the channel you dragged it to.

Chat and accounts:

19. Link your account with `!link` in a direct message, then send `!help` in a direct message, in the text chat of the bot's channel and in an ordinary text channel. The first two are answered where you asked, the last isn't.
20. Play a Track with `*`, `_` and `[` in its title, with both *When a Track starts* settings on. The announcement in the channel's chat shows the title as it is, and so does the bot's custom status in the member list. Stop: the status goes away.
21. Send `!yt` or `!ytstream` with a link, once pasted as it is and once as `<link>`. Both play.
22. Send `!reset` in the channel's chat: it asks for a direct message. Send it in one: you get a link.
23. In the bot's channel, press a Stream Deck key with a Sound at "Where I am": it plays there. In another channel it is refused.
24. Click **Regenerate** for the bot token in Fluxer: the Instance disconnects and says the token isn't accepted. Enter the new one and connect: it plays again.

Note what failed in an issue, with the time, so that it can be found in the Host's log.
