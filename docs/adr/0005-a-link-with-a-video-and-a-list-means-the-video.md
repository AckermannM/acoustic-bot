# A link with a video and a list means the video

A YouTube link copied while watching names both the video and the list it was opened from (`watch?v=X&list=…`). yt-dlp expands such a link to the whole list by default, so in the first beta a User who pasted a song opened from a **Mix** got about 50 Streams, and Play & save filled the Library with a Library Playlist whose link gives different items on every Refresh. We decided that **a link with a video and a list means the video**: every link lookup passes yt-dlp `--no-playlist`, and the answer says the video was part of a playlist and gives the playlist's own link. **A playlist expands only from a playlist link**, one that names a list and no video. **A Mix never expands**: with a video it is that video, without one it is refused with a reason. **On the web a playlist is confirmed before it is queued**, showing its name and how many items will be queued; chat commands are deliberate and need no confirmation.

Decided in "Link jobs: video-plus-list links play the video, playlists confirm, progress and buffering" (#119).

## Rules

- **The same everywhere.** Play, Queue and Play & save on the web, and `!ytstream`, `!qytstream`, `!yt` and `!qyt` in chat, follow one rule.
- **A Mix is a YouTube list whose ID starts `RD`, except YouTube Music's curated playlists (`RDCLAK5uy_`).** Those are fixed lists and expand like any playlist. It is refused before yt-dlp runs when the link names no video, and refused too if yt-dlp ever expands one, so no Library Playlist is made from a Mix.
- **One cap for playlist links.** Streams and saves take as many of a playlist's items as the Host's playlist link setting allows.

## Considered Options

- **Expand the list, as yt-dlp does:** what the first beta did; it plays what the User didn't ask for, and a Mix never ends.
- **Ask in every case which was meant:** a modal for the common case of one song, and no way to ask in chat.
- **Play a Mix as an endless radio:** a different feature (a Station-like autoplay), out of scope; a Mix's items change per person, so a saved one can't be refreshed.
