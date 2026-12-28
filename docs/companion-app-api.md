# Companion App API

A **Companion App** (a Stream Deck plugin, a script, a generic HTTP tool) acts for one User through the same `/api/v1` the web UI uses, with a token instead of a sign-in. This page covers the plain HTTP calls an app makes.

## Getting a token

An app gets its token by pairing, or the User creates a personal token for it.

### Pairing

Pairing follows the device-code flow of [RFC 8628](https://www.rfc-editor.org/rfc/rfc8628): the app shows a short code and a link, the User approves it in the web UI, and the app receives its token. Nothing secret is copied by hand. The two calls the app makes need no token.

1. Ask for a code, naming the app and the scopes it wants:

   ```sh
   curl -X POST -H "Content-Type: application/json" \
     -d '{"name":"Stream Deck","scopes":["sounds:read","sounds:play"]}' "$HOST/api/v1/apps/device-codes"
   ```

   ```json
   {"deviceCode":"…","userCode":"BCDF-GHJK","verificationUrl":"https://music.example.org/pair?code=BCDF-GHJK","expiresIn":600,"interval":5}
   ```

   Keep `deviceCode` secret. Show the User `userCode` and `verificationUrl`, which opens the web UI's **Pair an app** page with the code filled in (`/pair` without it asks for the code). The code lasts `expiresIn` seconds (10 minutes). One client may ask for 20 codes an hour; more get `429`.

2. Poll, waiting `interval` seconds before the first poll and between polls:

   ```sh
   curl -X POST -H "Content-Type: application/json" \
     -d '{"deviceCode":"…"}' "$HOST/api/v1/apps/device-codes/token"
   ```

   The answer is always `200` with a `status`:

   | `status` | Means | What the app does |
   |----------|-------|-------------------|
   | `pending` | The User hasn't answered yet. | Poll again after `interval` seconds. |
   | `slow_down` | It polled too soon. `interval` is now 5 s longer. | Wait the new `interval` from now on. |
   | `approved` | Approved: `token` holds the token, handed out this once. The device code is spent. | Keep the token. |
   | `denied` | The User denied it. | Stop; start again only if asked. |
   | `expired` | The code ran out, was already spent, or was dropped (Companion Apps were switched off). | Stop; ask for a new code. |

The User may keep fewer scopes than the app asked for and limit it to some Instances; the app learns what it got from what its token may do. The paired app is listed under **My apps** as *Paired*. Approving needs the *authorise my own* Permission. The web UI's calls behind the page are `GET /api/v1/apps/device-codes/{userCode}` (the app and its scopes), `POST …/{userCode}/approve` with `{"scopes":[…],"instances":[…]}` (`instances` optional, none for all; scopes not asked for are refused with `400`) and `POST …/{userCode}/deny`. A User who enters 10 wrong codes in 10 minutes is refused with `429` for a while.

### A personal token

Open **My apps** from the account menu in the web UI and choose **Create a personal token**. Name it, tick its scopes and, optionally, the Instances it may use (none ticked: every Instance). The token, starting `acb_`, is shown **once**: copy it then. The Host keeps only its hash.

Creating a token needs the *authorise my own* Permission (the Listener Role has it). My apps lists each app with its scopes, Instances, when you authorised it and when it was last used (to the minute), and **Revoke** stops its token at once.

## Authentication

Send the token on every request:

```
Authorization: Bearer acb_…
```

A request with a token is judged by the token alone; a session cookie sent with it is ignored. Requests from scripts carry no `Origin` header and pass the Host's cross-origin protection unchanged.

What the token may do is, at the time of each request:

- the User's current Permissions (losing a Role limits the app on its next request),
- cut down to what the route's scope admits, if the token holds that scope,
- on the Instances the grant names, or every Instance if it names none.

## Scopes

| Scope | Admits |
|-------|--------|
| `sounds:read` | `GET /api/v1/sounds`; `sounds` events on the [WebSocket](#live-updates-websocket) |
| `sounds:play` | `POST /api/v1/sounds/{id}/play`, `POST /api/v1/sounds/stop` |
| `playback:read` | `GET /api/v1/instances`, `GET /api/v1/instances/{id}` (its status, with the Queue), `GET /api/v1/instances/where-i-am?for=read`; Instance events on the [WebSocket](#live-updates-websocket) |
| `playback:control` | `GET /api/v1/instances/where-i-am?for=control`, `POST /api/v1/instances/{id}/pause`, `/resume`, `/next`, `/previous`, `/seek`, `/volume`, `PUT /api/v1/instances/{id}/repeat`, `POST /api/v1/instances/{id}/queue` and `/queue/front` |

Every other route refuses every token with `403`: Streams, downloads, Playlists, removing from the Queue, Library and Sound changes, settings, administration, and My apps itself (an app can't list or revoke apps).

With a grant limited to some Instances, `GET /api/v1/instances` lists only those, and any other Instance is refused with `403`.

## Calls

The examples use `HOST=https://music.example.org` and `TOKEN=acb_…`.

List the Sounds (`sounds:read`):

```sh
curl -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/sounds"
```

Play a Sound (`sounds:play`). `instance` is the Instance's ID, or `null` for "where I am": the Instance in the voice channel one of your linked Voice identities is in, on TeamSpeak or Fluxer. Instances the token may not use are skipped. The answer is the Instance it played on.

A Sound plays only where you are: on an Instance whose channel holds one of your linked Voice identities. That holds for a named Instance too, and for everyone, Owners included. Naming an Instance whose channel you aren't in is refused with `409` and the code `not-in-that-channel`; nothing plays and the cooldown doesn't start. Without a linked Voice identity, no Sound plays. Each Instance's `youAreHere` says whether you are in its channel.

```sh
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"instance":null}' "$HOST/api/v1/sounds/3/play"
```

Stop the Sound that plays, whoever started it (`sounds:play`). Stopping works from anywhere:

```sh
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"instance":1}' "$HOST/api/v1/sounds/stop"
```

List the Instances and what they play (`playback:read`); one Instance, with its Queue, is `GET /api/v1/instances/{id}`:

```sh
curl -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/instances"
```

Find the Instance "where I am", as `GET /api/v1/instances/{id}` shows it. Of the connected Instances in a channel with one of your linked Voice identities, and that the token may use for what `for` names, the one with the lowest ID; with none, `409` with the code `not-where-i-am`. `for` is:

- `read` (the default, `playback:read`): to show what plays there. Any Instance the token may use counts.
- `control` (`playback:control`): to control playback there. Only Instances where the User has *control playback* count, so with two Instances in the channel it may find a different one from `read`.

The playback calls below name their Instance, so an app that controls playback "where I am" looks it up with `for=control` first:

```sh
curl -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/instances/where-i-am?for=read"
curl -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/instances/where-i-am?for=control"
```

Another value of `for` is refused with `400`; a token without the scope its `for` needs, with `403`.

Control playback (`playback:control`):

```sh
curl -X POST -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/instances/1/pause"
curl -X POST -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/instances/1/resume"
curl -X POST -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/instances/1/next"
curl -X POST -H "Authorization: Bearer $TOKEN" "$HOST/api/v1/instances/1/previous"
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"volume":40}' "$HOST/api/v1/instances/1/volume"
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"offsetMs":10000}' "$HOST/api/v1/instances/1/seek"
curl -X PUT -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"mode":"one"}' "$HOST/api/v1/instances/1/repeat"
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"trackId":42}' "$HOST/api/v1/instances/1/queue"
```

`seek` takes `positionMs` from the Track's start or `offsetMs` from where it plays now. `repeat` takes `off`, `one` or `playlist`. `queue` and `queue/front` take `trackId`, `stationId` or `folderId` from the Library.

## Live updates (WebSocket)

Rather than polling, an app can open the events WebSocket with its token:

```
GET wss://music.example.org/api/v1/events
Authorization: Bearer acb_…
```

The upgrade request is judged like any other request (see [Errors](#errors)): it needs `playback:read` or `sounds:read`, or it is refused with `403`. Send the header from a WebSocket client that can set one (Node.js, Python, a native app); browsers can't. Don't send an `Origin` header naming another site, or the upgrade is refused.

The app sends nothing. The Host sends JSON text messages, each with a `type`:

| `type` | Scope | Carries |
|--------|-------|---------|
| `instances` | (always, first) | `instances`: every Instance the app may use, as `GET /api/v1/instances` lists them. Without `playback:read`, `[]`. |
| `instance` | `playback:read` | `instance`: one Instance that changed or is new, as `GET /api/v1/instances/{id}` shows it: what it plays (`status.playing`, `status.sound`), its Queue (`status.queue`), paused, position, volume, and whether you are in its channel (`youAreHere`), which changes as you join or leave it and as you link or unlink a Voice identity. |
| `instanceRemoved` | `playback:read` | `id`: an Instance the app was told of was deleted. |
| `sounds` | `sounds:read` | Nothing else: a Sound was added, renamed or deleted. Fetch `GET /api/v1/sounds` again. |

```json
{"type":"instances","instances":[{"id":1,"name":"Lounge","connected":true,"status":{"state":"connected","playing":{"id":42,"title":"Song","artist":"Band"},"paused":false,"queue":[],"sound":null},"permissions":["playback.control"]}]}
{"type":"instance","instance":{"id":1,"status":{"sound":{"id":3,"name":"Airhorn"}}}}
{"type":"instanceRemoved","id":1}
{"type":"sounds"}
```

(The Instance objects are cut short here.) An app hears only of the Instances its grant covers, and the User's Permissions apply as they are at each event. It never hears of Library changes.

The Host closes the connection when the app may no longer listen, with one of these close codes. They are part of the API: an app may rely on them, and they keep their meaning.

| Close code | Means | What an app should do |
|------------|-------|-----------------------|
| `4401` | The token was revoked, or its User deleted. The reason says so. | Forget the token and ask to be authorised again. |
| `4409` | An Owner switched Companion Apps off. The reason says so. | Keep the token; reconnect later (it is refused with `409` until they are back on). |

Any other close (the Host restarting, the network) is worth a reconnect after a pause.

## Errors

Errors are JSON, `{"error": "…"}`, with a sentence fit to show the User. The sentence may change from one version to the next; to act on a refusal, read its `code`, which some refusals carry next to `error` and which keeps its meaning (see [Refusal codes](#refusal-codes)).

| Status | Means | What an app should do |
|--------|-------|-----------------------|
| `401` | The token is unknown, was revoked, or its User was deleted. | Forget the token and ask to be authorised again. |
| `403` | The token lacks the route's scope, the User lacks the Permission, the Instance is outside the grant, or no token may call the route. | Show the reason; don't retry. |
| `404` | No such Sound, Track or Instance. | Show the reason. |
| `409` | Companion Apps, or a feature such as the soundboard, are switched off on the Host; or the Instance isn't connected, nothing plays, or "where I am" found no Instance. | Keep the token; show the reason and try again later. |
| `429` | The Sound cooldown applies; `Retry-After` says how many seconds are left. Or, when pairing, too many codes were asked for from here. | Wait that long; for pairing, try again in an hour. |

While an Owner has Companion Apps switched off (or `ACOUSTIC_BOT_COMPANION_APPS_ENABLED=false`), every request with a token gets `409` with the reason instead of `401`, so an app keeps its token for when they are back on. Pairing answers `409` too, and codes asked for before are dropped: once back on, polling with one answers `expired`.

### Refusal codes

| `code` | Status | Means |
|--------|--------|-------|
| `not-where-i-am` | `409` | "Where I am" found no Instance: none of your linked Voice identities is in a channel with a connected Instance the token may use (for that purpose). |
| `not-in-that-channel` | `409` | A Sound was played on a named Instance whose channel holds none of your linked Voice identities. A Sound plays only where you are. |
| `instance-offline` | `409` | The Instance isn't connected. |
| `nothing-playing` | `409` | Nothing plays, so there is nothing to pause or seek in. |
| `nothing-paused` | `409` | Nothing is paused to resume. |
| `not-seekable` | `409` | What plays is live audio, which can't be sought in. |
| `nothing-before` | `409` | There is nothing to go back to. |
| `feature-off` | `409` | A Feature switch is off on the Host. `feature` names it: `companion-apps`, `soundboard`, `streaming`, `downloads`, `egress` or `password-reset`. |
| `sound-cooldown` | `429` | The Sound cooldown applies; `Retry-After` says how many seconds are left. |

```json
{"error":"An Owner turned off the soundboard in Host settings.","code":"feature-off","feature":"soundboard"}
```

A refusal without a `code`, or with one not listed here, is still a refusal: show its `error`.
