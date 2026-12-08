-- Sounds: short clips for the soundboard, played over the music (Phase 2).
-- Only stored for now: the SinusBot importer brings SinusBot's SFX Tracks in
-- as Sounds. Like a Track, a Sound's audio is a blob in the blob store,
-- which Tracks and Sounds may share. volume is the Sound's own volume in
-- percent, NULL to play it at the default. added_by is the User who added
-- it. Times are Unix seconds.
CREATE TABLE sounds (
    id          INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL CHECK (name <> ''),
    blob        TEXT    NOT NULL CHECK (length(blob) = 64),
    duration_ms INTEGER NOT NULL,
    volume      INTEGER CHECK (volume BETWEEN 1 AND 100),
    added_by    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL
) STRICT;

CREATE INDEX sounds_blob ON sounds (blob);

-- The SinusBot importer now also brings in Stations, Sounds and Playlists,
-- so its mapping gets a column for each. Otherwise as in 0018.
CREATE TABLE sinusbot_imports_new (
    kind        TEXT    NOT NULL CHECK (kind IN ('folder', 'track', 'station', 'sound', 'playlist')),
    sinusbot_id TEXT    NOT NULL,
    folder_id   INTEGER REFERENCES folders (id) ON DELETE SET NULL,
    track_id    INTEGER REFERENCES tracks (id) ON DELETE SET NULL,
    station_id  INTEGER REFERENCES stations (id) ON DELETE SET NULL,
    sound_id    INTEGER REFERENCES sounds (id) ON DELETE SET NULL,
    playlist_id INTEGER REFERENCES playlists (id) ON DELETE SET NULL,
    written     TEXT    NOT NULL,
    play_count  INTEGER NOT NULL DEFAULT 0,
    imported_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    imported_at INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (kind, sinusbot_id)
) STRICT;

INSERT INTO sinusbot_imports_new (kind, sinusbot_id, folder_id, track_id, written, play_count, imported_by, imported_at, updated_at)
SELECT kind, sinusbot_id, folder_id, track_id, written, play_count, imported_by, imported_at, updated_at FROM sinusbot_imports;

DROP TABLE sinusbot_imports;
ALTER TABLE sinusbot_imports_new RENAME TO sinusbot_imports;

CREATE INDEX sinusbot_imports_folder_id ON sinusbot_imports (folder_id);
CREATE INDEX sinusbot_imports_track_id ON sinusbot_imports (track_id);
CREATE INDEX sinusbot_imports_station_id ON sinusbot_imports (station_id);
CREATE INDEX sinusbot_imports_sound_id ON sinusbot_imports (sound_id);
CREATE INDEX sinusbot_imports_playlist_id ON sinusbot_imports (playlist_id);
