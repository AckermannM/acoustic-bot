-- What the SinusBot importer brought in: the SinusBot entry each folder and
-- Track came from, so a re-run updates it instead of adding it again. It is
-- also the item's record of having been imported from SinusBot.
--
-- written is what the import last wrote into the item (JSON); an item that
-- no longer matches it was edited in acoustic-bot and is left alone.
-- play_count is SinusBot's play count at that import, so a re-run adds only
-- the plays since. An item deleted in acoustic-bot keeps its row with a
-- NULL id, so a re-run doesn't bring it back. Times are Unix seconds.
CREATE TABLE sinusbot_imports (
    kind        TEXT    NOT NULL CHECK (kind IN ('folder', 'track')),
    sinusbot_id TEXT    NOT NULL,
    folder_id   INTEGER REFERENCES folders (id) ON DELETE SET NULL,
    track_id    INTEGER REFERENCES tracks (id) ON DELETE SET NULL,
    written     TEXT    NOT NULL,
    play_count  INTEGER NOT NULL DEFAULT 0,
    imported_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    imported_at INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (kind, sinusbot_id)
) STRICT;

CREATE INDEX sinusbot_imports_folder_id ON sinusbot_imports (folder_id);
CREATE INDEX sinusbot_imports_track_id ON sinusbot_imports (track_id);
