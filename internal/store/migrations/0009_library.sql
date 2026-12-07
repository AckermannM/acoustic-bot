-- Folders organise the Library into a tree: parent_id is NULL at the top.
-- Names are unique among siblings, ignoring case. A folder is deleted only
-- when it is empty, so the foreign keys restrict.
CREATE TABLE folders (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL CHECK (name <> ''),
    parent_id  INTEGER REFERENCES folders (id),
    created_at INTEGER NOT NULL
) STRICT;

CREATE UNIQUE INDEX folders_name ON folders (ifnull(parent_id, 0), name COLLATE NOCASE);

-- The folder a Track is in, NULL at the top of the Library.
ALTER TABLE tracks ADD COLUMN folder_id INTEGER REFERENCES folders (id);
CREATE INDEX tracks_folder_id ON tracks (folder_id);

-- Whether the Track's blob has cover art, read from the file on upload.
ALTER TABLE tracks ADD COLUMN has_cover INTEGER NOT NULL DEFAULT 0 CHECK (has_cover IN (0, 1));
