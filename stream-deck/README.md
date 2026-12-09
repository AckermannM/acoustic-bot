# acoustic-bot for Stream Deck

A Stream Deck plugin for [acoustic-bot](../README.md): keys that act on your acoustic-bot Host. The same plugin runs in Elgato's Stream Deck app on Windows and macOS and in [OpenDeck](https://github.com/nekename/OpenDeck) on Linux. Licensed [MIT](LICENSE), separately from the AGPL server.

It is a [Companion App](../GLOSSARY.md): it pairs with the Host and acts for you through the [Companion App API](../docs/companion-app-api.md), with a token you can revoke under **My apps** in the web UI.

## Keys

- **Play Sound** plays one of the Host's Sounds. Pick the Sound in the key's settings. It plays on the Instance in your TeamSpeak channel ("Where I am") unless you pin the key to an Instance. The key's title is the Sound's name; set its image in the Stream Deck app like any key's.

When a press fails, the key shows the app's alert, a few words in its title for a few seconds ("Not in a channel", "Wait 2 s", "Offline", "Off", "Not allowed", "Pair again"), and the full reason in its settings.

## Installing

You need an acoustic-bot Host with Companion Apps and the soundboard switched on, and a User there with *authorise my own* and *play a Sound*. To use "Where I am", link your TeamSpeak identity to your User.

Get `io.github.ackermannm.acoustic-bot.streamDeckPlugin` from a CI run (the **Stream Deck plugin** job's artifact) or build it (see [Developing](#developing)).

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
- A key that appears twice, and settings events that echo the plugin's own reads, change nothing.
- The manifest lists Windows, macOS and Linux; OpenDeck needs the `linux` entry to run the plugin with Node rather than Wine. Elgato's manifest schema knows only Windows and macOS, so `pnpm run build` validates the manifest without that entry and packs it with it.

## Developing

Node.js 20 or later (CI uses `.nvmrc`) and pnpm (pinned in `package.json`).

```sh
pnpm install
pnpm run lint
pnpm run check             # type-check and run the tests
pnpm run build             # build into the .sdPlugin folder and pack dist/*.streamDeckPlugin
node build.mjs --no-pack   # only build into the .sdPlugin folder
```

The code is in `src/`; the tests in `test/` run the plugin against a fake `/api/v1` (`test/fake-host.ts`) and a fake Stream Deck app (`test/fake-stream-deck.ts`). Only `src/elgato.ts` and `src/main.ts` touch Elgato's SDK. The icons are drawn by `assets/draw-icons.sh`.

To try a build in OpenDeck, copy the built `io.github.ackermannm.acoustic-bot.sdPlugin` folder into `~/.config/opendeck/plugins/` and restart OpenDeck. A symlink works too, with Developer mode on in OpenDeck's settings.

## Smoke test before a release

Neither app can be driven by CI. Before a release, on **OpenDeck on Linux** and on **Elgato's Stream Deck app on Windows**, with a fresh install of the release's `.streamDeckPlugin`:

1. Pair with a Host: the link and code show, and the browser opens (or Copy works). Approve; the settings say Paired.
2. Put a Play Sound key on a key, pick a Sound and leave the target at "Where I am". Join a TeamSpeak channel with an Instance and press it: the Sound plays and the key shows the OK mark.
3. Leave the channel and press it: the alert shows, the title says "Not in a channel" for a few seconds, and the settings show the reason.
4. Pin the key to an Instance and press it: the Sound plays there.
5. Revoke the app under My apps and press it: the title says "Pair again" and the settings ask to pair again.

Submitting the plugin to Elgato's marketplace or OpenDeck's plugin store is a manual step, outside this repo.
