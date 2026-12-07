-- Tracks in the Library. Their audio is a blob in the blob store, named by
-- the SHA-256 of its content (internal/blob); several Tracks may share one
-- blob. Every piece of metadata lives here, never in the blob. added_by is
-- the User who added the Track. Times are Unix seconds.
CREATE TABLE tracks (
    id          INTEGER PRIMARY KEY,
    blob        TEXT    NOT NULL CHECK (length(blob) = 64),
    title       TEXT    NOT NULL,
    artist      TEXT    NOT NULL DEFAULT '',
    album       TEXT    NOT NULL DEFAULT '',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    added_by    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL
) STRICT;

CREATE INDEX tracks_blob ON tracks (blob);

-- An Instance's playback volume in percent.
ALTER TABLE instances ADD COLUMN volume INTEGER NOT NULL DEFAULT 50 CHECK (volume BETWEEN 0 AND 100);
