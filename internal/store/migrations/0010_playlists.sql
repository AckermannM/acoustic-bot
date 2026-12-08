-- Playlists: named, ordered lists of Tracks in the Library. created_by is
-- the User who created one, for edit/delete own. Times are Unix seconds.
CREATE TABLE playlists (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL CHECK (name <> ''),
    created_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL
) STRICT;

-- A Playlist's Tracks in order of position; the same Track may appear
-- more than once. Deleting a Track takes it out of every Playlist.
CREATE TABLE playlist_tracks (
    playlist_id INTEGER NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
    position    INTEGER NOT NULL,
    track_id    INTEGER NOT NULL REFERENCES tracks (id) ON DELETE CASCADE,
    PRIMARY KEY (playlist_id, position)
) STRICT;

CREATE INDEX playlist_tracks_track_id ON playlist_tracks (track_id);

-- How an Instance plays Playlists: what it repeats ('one' arrives with
-- repeat one, #58) and whether it shuffles.
ALTER TABLE instances ADD COLUMN repeat TEXT NOT NULL DEFAULT 'off' CHECK (repeat IN ('off', 'one', 'playlist'));
ALTER TABLE instances ADD COLUMN shuffle INTEGER NOT NULL DEFAULT 0 CHECK (shuffle IN (0, 1));

-- What an Instance plays when it has nothing to play (idle) and when it
-- connects (startup): a Track or a Playlist, or nothing. A deleted Track
-- or Playlist leaves nothing.
ALTER TABLE instances ADD COLUMN idle_track_id INTEGER REFERENCES tracks (id) ON DELETE SET NULL;
ALTER TABLE instances ADD COLUMN idle_playlist_id INTEGER REFERENCES playlists (id) ON DELETE SET NULL;
ALTER TABLE instances ADD COLUMN startup_track_id INTEGER REFERENCES tracks (id) ON DELETE SET NULL;
ALTER TABLE instances ADD COLUMN startup_playlist_id INTEGER REFERENCES playlists (id) ON DELETE SET NULL;
