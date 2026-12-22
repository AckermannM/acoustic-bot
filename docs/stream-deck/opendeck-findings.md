# Stream Deck SDK on OpenDeck: findings

The check from #101. It tells the plugin tickets (#109, #110) which Stream Deck SDK calls OpenDeck honours on Linux.

## Setup

- OpenDeck 2.14.3, the Arch package `opendeck`, on CachyOS (Linux 7.3).
- System Node v22.23.1. OpenDeck starts Node plugins with the `node` on `PATH`.
- A Stream Deck MK.2 over USB.
- A throwaway probe plugin on `@elgato/streamdeck` 3.0.7, bundled into one ESM file with esbuild. It had one two-state key action and a property inspector written with a plain WebSocket. The manifest had `"SDKVersion": 2`, `"Software": { "MinimumVersion": "7.1" }`, `"Nodejs": { "Version": "20" }` and OS entries for windows, mac and linux.
- Results come from the probe's own log and the user watching the device and the OpenDeck window. Where OpenDeck's source (tag `v2.14.3`) explains a result, the file is named.

## Results

| Item | Result |
| --- | --- |
| Open a URL in the browser, from the plugin (`streamDeck.system.openUrl`) | **Works.** A tab opened in the default browser on every try. OpenDeck runs `xdg-open` (`open::that_detached`). |
| Open a URL from the property inspector (`openUrl` event) | **Works.** A tab opened. |
| A plain `<a href target="_blank">` link in the property inspector | **Doesn't work.** Nothing opens. OpenDeck only redirects `window.open(url, "_blank")` to the browser, not link clicks. |
| `showAlert` | **Works.** The alert overlay shows on the key for about 1.5 s. |
| `showOk` | **Works.** The OK overlay shows on the key for about 1.5 s. |
| `setTitle` | **Works**, including two-line titles (`\n`). Each call is answered with `titleParametersDidChange`. |
| `setState` on a two-state action | **Works.** The key switches between the two state images, with `DisableAutomaticStates: true` and the state set by the plugin. `keyDown`/`keyUp` payloads carry the current `state`. |
| Global settings, plugin write then read | **Works.** `setGlobalSettings` then `getGlobalSettings` returns what was written. Stored in `~/.config/opendeck/settings/<plugin folder>.json`. |
| Per-key settings, plugin write then read | **Works.** `setSettings` then `getSettings` returns what was written, and survives restarts. |
| Settings written from the property inspector | **Works.** The plugin gets `didReceiveSettings` and `didReceiveGlobalSettings`. |
| Property inspector → plugin (`sendToPlugin`) | **Works.** |
| Plugin → property inspector (`sendToPropertyInspector`) | **Works** while the inspector is open. `propertyInspectorDidAppear` and `propertyInspectorDidDisappear` arrive as the user opens and leaves the key. |
| Copy from the property inspector: a Copy button (`navigator.clipboard.writeText`) | **Works.** The pasted text was correct. |
| Copy from the property inspector: select text in a read-only field, Ctrl+C | **Works.** |
| Titles, alerts, OK and states with the OpenDeck window closed to the tray | **Works**, as the user reported. The key images are drawn by OpenDeck's hidden window, and they kept updating on the device. |

### Partly works or differs from Elgato's app

- **Settings replies don't echo the request `id`.** Stream Deck 7.1 sends back the `id` of a `getSettings` or `getGlobalSettings` request, and SDK v3 uses it to fire `onDidReceiveSettings` and `onDidReceiveGlobalSettings` only for inspector changes. OpenDeck reports version `7.1.0` but drops the `id`. So in OpenDeck those handlers also fire for the plugin's own `getSettings()` and `getGlobalSettings()` calls (`events/outbound/settings.rs`). The promise from the `get…()` call still resolves with the right value. Handlers must be harmless when they run for a read.
- **`willAppear` can arrive twice.** On startup the probe got two `willAppear` events for the same key about 300 ms apart. Setup on `willAppear` must not care how often it runs, for example not opening a second WebSocket.
- **The platform is reported as Windows.** Node plugins get `info.application.platform: "windows"` and `platformVersion: "10.0.19045.4474"`, the values OpenDeck uses for Wine plugins (`plugins/mod.rs` calls `make_info(…, true)` for Node). The property inspector gets `"linux"`. If the plugin ever needs the OS, it should use `process.platform`, not `streamDeck.info`.
- **The inspector page loads early.** OpenDeck loaded and connected the property inspector at startup, before the user opened it. `propertyInspectorDidAppear` still came only when the user selected the key. The inspector must not assume it is visible when it connects.

## Manifest fields for OpenDeck

- **`OS`** lists `linux` for OpenDeck, but not in `manifest.json`: Elgato's schema allows only `windows` and `mac`, and Elgato's Stream Deck app (7.6, Windows) refuses to install a package whose manifest lists `linux` ("requires Stream Deck 0.0 or newer"). The entry goes in `manifest.linux.json` beside it. OpenDeck (2.14.3 and newer) on Linux reads `manifest.<os>.json` and merges it into the manifest as a JSON merge patch (RFC 7386, `read_manifest`). Arrays are replaced, not merged, so the file carries the whole `OS` array OpenDeck should see; `[{ "Platform": "linux", "MinimumVersion": "0" }]` is enough. One `CodePath: "bin/plugin.js"` then serves all three. `CodePathLin` and `CodePaths` exist if Linux ever needs its own entry point.
- **Wine applies only to code paths that aren't JS.** In OpenDeck 2.14.3 a `CodePath` ending in `.js`, `.mjs` or `.cjs` is started with Node before the Wine case is checked (`plugins/mod.rs`), so this plugin would run with Node even without a `linux` entry. The override file is used anyway, so as not to rely on that ordering.
- **`CodePath`** must end in `.js`, `.mjs` or `.cjs` for OpenDeck to start it with Node. The bundle can be ESM if a `package.json` with `"type": "module"` sits in the plugin folder.
- **`Nodejs.Version` is ignored.** OpenDeck checks only that `node --version` is v20 or later, by comparing strings, and fails to start the plugin otherwise. `"Version": "20"` is fine for Elgato's app and harmless here. The README must say that OpenDeck users need Node 20+ installed and on `PATH`.
- **`Software.MinimumVersion: "7.1"`**, which SDK v3 needs, is accepted: OpenDeck reports itself as 7.1.0.
- Images may be given without an extension, as in Elgato's manifests. OpenDeck tries `.svg`, then `@2x.png`, then `.png`.

## Installing a local build in OpenDeck

1. Build the bundle so that `<uuid>.sdPlugin/` holds `manifest.json`, the JS bundle, images and the inspector HTML, with no runtime `node_modules`.
2. Copy the `<uuid>.sdPlugin` folder into `~/.config/opendeck/plugins/`. The folder name becomes the plugin's ID in OpenDeck.
3. Load it, by either:
   - restarting OpenDeck (tray menu → Restart, or quit and start it again); or
   - running `opendeck --reload-plugin <uuid>.sdPlugin` while OpenDeck runs. The command goes to the running instance and starts (or restarts) that one plugin. This was read in the source, not tried.
4. Drag the action onto a key from the action list in the OpenDeck window.

Alternatives:

- OpenDeck can also install a zipped `.streamDeckPlugin` file from its Plugins page. It unpacks the file into the same folder.
- **A symlink** in `plugins/` to a build folder starts the plugin, but only works fully with **Developer mode** on in OpenDeck's settings. Without it, OpenDeck refuses (403) to serve the property inspector and images from outside `~/.config/opendeck` (`plugins/webserver.rs`). Copying needs no setting.

Logs: the plugin's stdout and stderr go to `~/.local/share/opendeck/logs/plugins/<uuid>.sdPlugin.log`. OpenDeck's own log, including `logMessage` lines from the plugin or inspector, is `~/.local/share/opendeck/logs/opendeck.log`.

## #97's fallback plan

Nothing found breaks it.

- **Copyable pairing link and code:** the plan holds. A Copy button using `navigator.clipboard.writeText` works, and so does selecting a read-only field and pressing Ctrl+C. `openUrl` also works, so on this setup the browser opens by itself too.
- **Errors in the title and the inspector:** the plan holds. `setTitle` and `sendToPropertyInspector` work, and so does `showAlert`.
- **One trap for the pairing UI:** the verification URL must not be a plain link in the inspector, because clicking one does nothing in OpenDeck. Open it with the `openUrl` event (or `window.open(url, "_blank")`), and still show it as copyable text.
- The Pause/Resume key's two states work, and so do global settings for storing the token.
