# Optional features have a Feature switch, which also binds Owners

Permissions decide *who* may use a feature, but an Owner holds every Permission, and some features are used without signing in at all (the public password-reset form). So an Owner had no way to say "this Host doesn't do that". We decided that every optional feature gets a **Feature switch**: a Host setting that turns the feature off for everyone, Owners, Guests and Companion Apps included. A sysadmin can force each switch on or off from the environment, over whatever the web UI says.

Decided in "Host settings to switch features off" (#86).

## Rules

- **Every optional feature gets one.** A spec that adds an optional feature (Registration, the Soundboard, …) defines its switch: what "off" hides, what it refuses, and what happens to work already under way. Core features (the Library, Queues, playback) have none.
- **Off means off, for everyone.** The web UI hides the feature; chat commands and the API refuse it with a reason that says an Owner turned it off (the API with `409`). An off feature does no work, including after a restart: queued work for it is dropped, and work already started finishes unless its User could cancel it. Work that can be cancelled stops as if cancelled the moment the switch goes off, and whoever started it is told why: switching downloads off stops a running playlist save, the item it is downloading included (amended by #119). Its data (settings, pairings) is kept for when it is switched back on.
- **Who switches it:** anyone with *edit Host settings*, on one **Features** card. Each change goes to the Activity log.
- **The environment wins.** Each switch has one variable, `ACOUSTIC_BOT_<FEATURE>_ENABLED`, taking `true` or `false` (any case) and nothing else; any other value stops the Host from starting. Unset or empty leaves it to the web UI. A forced switch is shown locked with the variable's name, and the web UI's saved choice is kept underneath for when the variable goes. Forced values are logged at startup, not in the Activity log.
- **A switch allows, it never supplies.** A feature switched on still needs its setup (SMTP, yt-dlp). One forced on without it is a **Host problem**: warned in the server log when it starts and shown on the Health card while it lasts.

## Considered Options

- **Permissions only:** can't bind Owners, and can't reach features used signed-out.
- **A Permission-like limit that Owners skip:** adds nothing an Owner can't already do by taking the Permission out of every Role.
- **A `_DISABLED` variable for features that default on:** one suffix for every switch is easier to remember, and avoids `_DISABLED=false`.
- **Switches for core features, to slim the web UI down:** not the problem we had; Permissions already hide what a User can't use.
