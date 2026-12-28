# Fluxer through fluxer-go and LiveKit, though Fluxer will replace LiveKit

Fluxer becomes a **Voice platform** next to TeamSpeak 3 (#152). Its adapter is built on **fluxer-go** and its voice module, which uses **LiveKit's Go SDK**; all three are pinned to exact releases and imported by the adapter alone. We do this although Fluxer is replacing LiveKit with a voice server of its own that, as documented in December 2026, refuses every bot. Self-hosted installations can't run that server yet, our community needs music during its pilot, and there is no other supported way into a voice channel. **We accept that the voice part of the adapter may have to be rewritten, or that Fluxer support may end, when self-hosted installations move.** An installation that has moved shows Users the reason, not an endless reconnect.

**Tested by a spike** (#154, 2026-12-28, fluxer-go `v0.2.0`, its voice module `v0.1.0` and LiveKit's SDK `v2.19.0` on our own installation in single-community mode): joining, stereo Opus at 128 kbit/s with our own pacing, being moved, coming back after a lost connection, staying away after a disconnect by a moderator, presence, speaking detection, and chat by direct message and in the voice channel. It builds without cgo.

Not tested: a run from the server acoustic-bot is deployed on, which also runs Fluxer, and more than about 90 seconds of music without a break. Both are left to the release check (#165).

## Rules

- **Fluxer is a core feature, like TeamSpeak, and has no Feature switch** (ADR 0004): a **Host** without a Fluxer **Instance** never contacts Fluxer unless a **User** checks a **bot account** to create one.
- **A moderator's disconnect and a failure look the same on the gateway:** both say the bot left voice. LiveKit's "removed by server" can come too late to wait for. So the state of the room decides: still healthy means someone disconnected the bot, already broken or recently reconnecting means a failure.
- **The adapter subscribes to everyone's audio and throws it away.** LiveKit only says who is speaking among the participants one subscribes to, and ducking needs that. That means voices: videos and the sound of shared screens aren't subscribed to.
- **Another bot is neither company nor talk.** An **Instance** whose channel holds only bots counts as alone, and what a bot plays doesn't duck the music; otherwise two Instances in one channel would keep each other playing and turn each other down. This differs from TeamSpeak, which doesn't tell bots from people: there, another bot counts as a person, as before.
- **A small crackle when the music is cut off or starts again is accepted.** Fading in after a reconnect was tried and made no audible difference worth having.

## Considered Options

- **Our own small client on LiveKit's SDK:** no dependence on a library that is two months old, has one author and calls itself unstable before 1.0, but the gateway, resuming and rate limits would be ours to write. Kept as the fallback; the adapter's boundary makes the switch local.
- **Wait for Fluxer's new voice server:** no date for bots or for self-hosting, and no music until then.
- **Drive the Fluxer web client in a headless browser:** heavy, fragile, and a user account posing as a bot.
