# acoustic-bot for Stream Deck

A Stream Deck plugin for [acoustic-bot](../README.md): keys that act on your acoustic-bot Host. The same plugin runs in Elgato's Stream Deck app on Windows and macOS and in [OpenDeck](https://github.com/nekename/OpenDeck) on Linux. Licensed [MIT](LICENSE), separately from the AGPL server.

It is a [Companion App](../GLOSSARY.md): it pairs with the Host and acts for you through the [Companion App API](../docs/companion-app-api.md), with a token you can revoke under **My apps** in the web UI.

## Keys

- **Play Sound** plays one of the Host's Sounds. Pick the Sound in the key's settings. It plays on the Instance in your voice channel, on TeamSpeak or Fluxer ("Where I am") unless you pin the key to an Instance. Either way a Sound plays only where you are: a pinned key plays only while you are in its Instance's channel, and is refused ("Not in its channel") otherwise. The key's title is the Sound's name; set its image in the Stream Deck app like any key's.
- **Stop Sounds** stops the Sound that plays, whoever started it.
- **Skip** plays what comes next.
- **Pause/Resume** pauses the music, or resumes it when it is paused. Its image follows the music live: the pause sign while it plays, the play sign while it is paused, whoever paused it.
- **Volume +** and **Volume −** turn the volume up or down by the key's step (10 % unless you set another), and stop at 0 and 100 %.
- **Now playing** shows "Artist – Title" of what plays, and follows it live. Pressing it looks again, and says why when it can't (for example "Not in a channel").

Each of them acts on the Instance where you are, or on the one you pin in its settings. The live keys hear of changes over one connection to the Host, shared by every key, which reconnects by itself after a drop. A key that follows "Where I am" also notices within about 15 seconds when you move to another channel.

When a press fails, the key shows the app's alert, a few words in its title for a few seconds ("Not in a channel", "Not in its channel", "Wait 2 s", "Offline", "Off", "Not allowed", "Pair again"), and the full reason in its settings.

## Installing

You need an acoustic-bot Host with Companion Apps and the soundboard switched on, and a User there with *authorise my own* and *play a Sound* (and *playback control* for Skip, Pause/Resume and Volume). Link your TeamSpeak identity or Fluxer account to your User, under **Voice identities** in the web UI: Sounds play only in a channel you are in, and "Where I am" finds the Instance by it.

Get `io.github.ackermannm.acoustic-bot.streamDeckPlugin` from the [release](https://github.com/AckermannM/acoustic-bot/releases) of your Host's version. Unreleased builds come from a CI run (the **Stream Deck plugin** job's artifact) or from building it (see [Developing](#developing)).

### Elgato's Stream Deck app (Windows, macOS)

Stream Deck 7.1 or later. Double-click the `.streamDeckPlugin` file; the app installs it. The app brings its own Node.js.

### OpenDeck (Linux)

OpenDeck runs the plugin with the **system's Node.js, version 20 or later, which must be on `PATH`** (`node --version`). It doesn't bring its own. Without it the plugin doesn't start.

Install the `.streamDeckPlugin` file from OpenDeck's **Plugins** page, or unzip it and copy the `io.github.ackermannm.acoustic-bot.sdPlugin` folder into `~/.config/opendeck/plugins/` and restart OpenDeck.

The plugin's log is `~/.local/share/opendeck/logs/plugins/io.github.ackermannm.acoustic-bot.sdPlugin.log`.

## Pairing

1. Put a Play Sound key on your Stream Deck and select it to open its settings.
2. Enter your Host's URL (such as `https://music.example.org`) and press **Pair**.
3. The plugin shows a code and a link, and asks the app to open the link in your browser. If no browser opens (it may not in some setups), press **Open** or **Copy** the link and open it yourself.
4. Sign in to the web UI if asked, check the app and its scopes, and approve. You may untick scopes or limit it to some Instances.
5. The settings say **Paired with …** within a few seconds. One pairing serves every acoustic-bot key.

If the Host revokes the token (you revoked it under My apps, or your User was deleted), the next press says **Pair again**, and the settings ask you to pair again.

## How it handles OpenDeck

[docs/stream-deck/opendeck-findings.md](../docs/stream-deck/opendeck-findings.md) records which Stream Deck SDK calls OpenDeck 2.14.3 honours. The plugin works when any of them does nothing:

- Pairing always shows the link and code to copy, besides asking the app to open the link. The link is opened through the app (`openUrl`), as a plain link in the settings does nothing in OpenDeck.
- A refusal is always shown in the title and the settings, besides the alert.
- A key that appears twice, and settings events that echo the plugin's own reads, change nothing; in particular they don't open a second connection to the Host.
- Pause/Resume shows its state through the key's two images, which OpenDeck honours, even with its window closed to the tray.
- `manifest.json` lists only Windows and macOS, as Elgato's manifest schema allows, so one package installs in both apps and `pnpm run build` packs it with validation on. The `linux` entry is in `manifest.linux.json` beside it, which OpenDeck on Linux merges into the manifest and Elgato's app ignores.

## Developing

Node.js 20 or later (CI uses `.nvmrc`) and pnpm (pinned in `package.json`).

```sh
pnpm install
pnpm run lint
pnpm run check             # type-check and run the tests
pnpm run build             # build into the .sdPlugin folder and pack dist/*.streamDeckPlugin
VERSION=0.1.0-beta.1 pnpm run build  # likewise, with that release's version (0.1.0.1) in the packed manifest
node build.mjs --no-pack   # only build into the .sdPlugin folder
```

The code is in `src/`; the tests in `test/` run the plugin against a fake `/api/v1` and its events WebSocket (`test/fake-host.ts`) and a fake Stream Deck app (`test/fake-stream-deck.ts`). Only `src/elgato.ts` and `src/main.ts` touch Elgato's SDK. The icons are drawn by `assets/draw-icons.sh`.

To try a build in OpenDeck, copy the built `io.github.ackermannm.acoustic-bot.sdPlugin` folder into `~/.config/opendeck/plugins/` and restart OpenDeck. A symlink works too, with Developer mode on in OpenDeck's settings.

## Smoke test before a release

Neither app can be driven by CI. Before a release, on **OpenDeck on Linux** and on **Elgato's Stream Deck app on Windows**, with a fresh install of the release's `.streamDeckPlugin`:

1. Pair with a Host: the link and code show, and the browser opens (or Copy works). Approve; the settings say Paired.
2. Put a Play Sound key on a key, pick a Sound and leave the target at "Where I am". Join a voice channel with an Instance (TeamSpeak or Fluxer) and press it: the Sound plays and the key shows the OK mark.
3. Leave the channel and press it: the alert shows, the title says "Not in a channel" for a few seconds, and the settings show the reason.
4. Pin the key to the Instance in your channel and press it: the Sound plays there. Pin it to an Instance in another channel and press it: it is refused with "Not in its channel", and nothing plays.
5. Put one each of Stop Sounds, Skip, Pause/Resume, Volume +, Volume − and Now playing on keys, all at "Where I am", and start music on the Instance in your channel (queue a few Tracks):
   - Now playing shows "Artist – Title" within a second or two. Skip it from the web UI: the key follows.
   - Press Pause/Resume: the music pauses and the key shows the play sign. Resume it from the web UI: the key goes back to the pause sign. Press it again: the music pauses.
   - Press Skip: the next Track plays and Now playing follows.
   - Press Volume + and Volume −: the web UI's volume moves by 10. Set the step to 25 in one key's settings and press it: it moves by 25. Press Volume + until the volume is 100 and once more: it stays 100.
   - Play a long Sound and press Stop Sounds: it stops.
6. Pin each of those keys to another Instance and repeat a press or two: they act there, and Now playing and Pause/Resume show that Instance.
7. With "Where I am" keys showing, move to a channel with another Instance: within about 15 seconds Now playing and Pause/Resume show that one.
8. Restart the Host while the keys show: within a minute of it coming back, Now playing and Pause/Resume follow the music again without touching the plugin.
9. On OpenDeck, close its window to the tray and pause from the web UI: the Pause/Resume key still changes.
10. Revoke the app under My apps: the settings ask to pair again at once (the Host closes the live connection), and the next press of any key says "Pair again".

Submitting the plugin to Elgato's marketplace or OpenDeck's plugin store is a manual step, outside this repo.
