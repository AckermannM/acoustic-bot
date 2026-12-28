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

**Bot account**:
An account for bots on a **Voice platform**, made there and entered with its secret bot token, that an **Instance** on Fluxer signs in with instead of a generated identity; no two **Instances** share one.
_Avoid_: Bot (alone), application (Fluxer's name for what holds the account), user account

**Voice server**:
The one place on a **Voice platform** an **Instance** connects to, with its own channels and members: a TeamSpeak server or a Fluxer community. A Fluxer installation can hold several communities, each a Voice server of its own.
_Avoid_: Server (alone), TS, guild, Fluxer voice server (Fluxer's own name for a media backend)

**Egress**:
A small service on a residential network, paired with a **Host** and owned by the **User** who paired it, that carries downloads out through its own IP address for the **Users** it is shared with.
_Avoid_: Proxy, tunnel, relay, VPN

**Feature switch**:
A Host setting that turns one optional feature off for everyone on the **Host**, **Owners** included; unlike a **Permission**, it decides whether a feature exists there at all, not who may use it.
_Avoid_: Feature flag, toggle, kill switch

**Host problem**:
A condition on a **Host** that keeps something it should do from working, such as a **Feature switch** forced on without the setup it needs; it lasts until fixed.
_Avoid_: Alert, error, incident, warning

**Voice platform**:
The kind of voice service a **Voice server** belongs to: TeamSpeak 3, TeamSpeak 6, Fluxer or, possibly later, Discord.
_Avoid_: Backend, protocol

### Media

**Library**:
All stored **Tracks**, **Stations**, their metadata and **Playlists** on a **Host**, shared by every **Instance**.
_Avoid_: Store, collection, media folder

**Track**:
One playable piece of music in the **Library**, with its metadata.
_Avoid_: Song, file, entry

**Folder**:
A named place in the **Library** that holds **Tracks** and other Folders, nested to any depth, each Track and Folder sitting in exactly one Folder or at the top of the **Library**. The top of the **Library** is not itself a Folder: it has no name, can't be renamed, moved or deleted, and the API names it with null instead of a Folder ID.
_Avoid_: Directory, media folder, album (an album is a **Track**'s metadata), root folder

**Up**:
Going from the open **Folder** to the Folder it sits in, or to the top of the **Library**.
_Avoid_: Back (Back retraces the browser's history), parent

**Playlist**:
A named, ordered list of **Tracks** kept in the **Library** that any **Instance** can play.

**Queue**:
The ordered list of upcoming **Tracks**, **Stations** and **Streams** one **Instance** will play next, ahead of any **Playlist** it is playing.
_Avoid_: Playlist (a Playlist is stored; a Queue belongs to an Instance's current playback)

**Play history**:
The last 20 **Tracks** that started on one **Instance**, from the **Queue**, a **Playlist** or played directly, which *previous* goes back through; it lasts through reconnects and is cleared when the **Instance** disconnects.
_Avoid_: Recently played, history (alone), Queue (the Queue is what plays next)

**Stream**:
Audio from a link that an **Instance** plays without adding it to the **Library**; it can be saved as a **Track** afterwards.
_Avoid_: Track (a Track is stored), URL entry, radio (a saved radio link is a Station)

**Mix**:
A list of videos YouTube makes up for whoever looks at it, different for each person and without end; it is never played or saved whole, only the one video a link to it names. Its list ID starts `RD`; YouTube Music's curated playlists (`RDCLAK5uy_…`) start the same but are fixed lists, so they are playlists, not Mixes.
_Avoid_: radio (YouTube's name for it; a radio here is a Station), autoplay, playlist (a playlist link expands, a Mix never does)

**Station**:
A saved link to a live audio stream, such as internet radio, kept in the **Library**; it plays without end and is never downloaded.
_Avoid_: URL entry (SinusBot's term), radio, Stream (a Stream is an unsaved link)

**Link job**:
One link request in progress, from the web or chat, to play a link as **Streams** or save it to the **Library**: who asked for it, which phase it is in (waiting for an **Egress**, reading the link, fetching an item) and why it is slow, until it is done, fails or is cancelled. On the web, one that finds a playlist stops and offers it until its User confirms it.
_Avoid_: Download (a Link job may only stream), task, request

**Pending item**:
A **Queue** item of a playlist save not saved to the **Library** yet: it has the title, artist and length from the playlist's listing and the **Link job** it belongs to, but no audio, and becomes its **Track** once saved.
_Avoid_: Placeholder, stub

### Access

**User**:
A person with an account on a **Host**, whose permissions decide what they may do there.
_Avoid_: Account, member, client

**Owner**:
A **User** who holds every **Permission** on the **Host** regardless of **Grants**; a Host always has at least one.
_Avoid_: Superuser, root, admin (Admin is a **Role**)

**Permission**:
The right to do one specific thing on a **Host** or an **Instance**, such as skipping the current item in a **Queue**.
_Avoid_: Privilege, right, flag

**Role**:
A named set of **Permissions** (e.g. Admin, Curator, Listener) that is handed out through **Grants**.
_Avoid_: Group (reserved for TeamSpeak server groups), rank

**Grant**:
The assignment of a **Role** to a **User**, a TeamSpeak server group or the **Guest**s, either Host-wide or for a single **Instance**.
_Avoid_: Binding, assignment

**Voice identity**:
A **User**'s identity on a **Voice platform** (a TeamSpeak UID, or an account on one Fluxer installation, which counts in all its communities) linked to their **User**, who may have several, so the bot recognises them in voice-server chat and knows which channel they are in: a **Sound** plays only on an **Instance** whose channel holds one of them.
_Avoid_: UID binding, account link

**Guest**:
Anyone on a **Voice server** who is neither a recognised **User** nor covered by a server-group **Grant**.
_Avoid_: Anonymous, everyone

**Companion App**:
An external client (e.g. a Stream Deck plugin) that a **User** authorises to act on their behalf with a scoped subset of that **User**'s permissions.
_Avoid_: Integration, bot, API client

**Companion App grant**:
What a **User** authorised one **Companion App** to do: its **Scopes** and, optionally, the **Instances** it may use, with a token shown once. It is either paired (through a short code the User approves) or a personal token the User created, and lives until revoked or the **User** is deleted. Listed under *My apps*.
_Avoid_: API key, OAuth client, Grant (that is a **Role** handed out)

**Scope**:
A kind of call a **Companion App grant** admits: `sounds:read`, `sounds:play`, `playback:read` or `playback:control`. An app's rights are its **User**'s current **Permissions** cut down to its **Scopes** and **Instances**.
_Avoid_: Permission (a **Scope** never adds one)

**Activity log**:
The record of who changed the **Library**, skipped or removed **Queue** items, changed **Roles**, **Grants** or **Owners**, turned a **Feature switch** on or off, added, edited or deleted **Sounds**, authorised or revoked a **Companion App**, or signed in on a **Host**, read by **Users** with *manage Users* and kept 30 days unless the Host settings say otherwise.
_Avoid_: Audit log, history (that is **Play history**)

### Soundboard

**Sound**:
A short clip triggered on demand (e.g. from a **Companion App**) that plays immediately and never enters a **Queue**.
_Avoid_: Track, sample, effect
