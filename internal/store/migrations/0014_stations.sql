-- Stations: saved links to live audio streams, such as internet radio,
-- kept in the Library beside Tracks. A Station is never downloaded: it has
-- no blob, only its link. added_by is the User who added it, for edit and
-- delete own. Times are Unix seconds. Like a Track, a Station keeps its
-- folder from being deleted until it has gone.
CREATE TABLE stations (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL CHECK (name <> ''),
    url        TEXT    NOT NULL CHECK (url <> ''),
    folder_id  INTEGER REFERENCES folders (id),
    added_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL
) STRICT;

CREATE INDEX stations_folder_id ON stations (folder_id);
