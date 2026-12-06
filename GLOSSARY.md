# acoustic-bot

A self-hosted music bot for voice platforms (TeamSpeak first), managed through a web UI, chat commands and companion apps.

## Language

### Hosting

**Host**:
One running acoustic-bot installation, which owns the **Library** and runs many **Instances**.
_Avoid_: Server (reserved for the **Voice server**), bot

**Instance**:
One bot identity connected to one **Voice server**, with its own nickname, channel, **Queue** and playback state.
_Avoid_: Bot, client, connection

**Voice server**:
The TeamSpeak (or, later, Discord) server an **Instance** connects to.
_Avoid_: Server (alone), TS

**Voice platform**:
The kind of voice service a **Voice server** belongs to: TeamSpeak 3, TeamSpeak 6 or Discord.
_Avoid_: Backend, protocol

### Media

**Library**:
All stored **Tracks**, their metadata and **Playlists** on a **Host**, shared by every **Instance**.
_Avoid_: Store, collection, media folder

**Track**:
One playable piece of music in the **Library**, with its metadata.
_Avoid_: Song, file, entry

**Playlist**:
A named, ordered list of **Tracks** kept in the **Library** that any **Instance** can play.

**Queue**:
The ordered list of upcoming items one **Instance** will play next.
_Avoid_: Playlist (a Playlist is stored; a Queue belongs to an Instance's current playback)

### Access

**User**:
A person with an account on a **Host**, whose permissions decide what they may do there.
_Avoid_: Account, member, client

**Companion App**:
An external client (e.g. a Stream Deck plugin) that a **User** authorises to act on their behalf with a scoped subset of that **User**'s permissions.
_Avoid_: Integration, bot, API client

### Soundboard

**Sound**:
A short clip triggered on demand (e.g. from a **Companion App**) that plays immediately and never enters a **Queue**.
_Avoid_: Track, sample, effect
