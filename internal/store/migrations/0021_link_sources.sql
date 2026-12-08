-- The link a Track or Playlist was downloaded from with yt-dlp (PRD 4.5),
-- NULL for one uploaded, imported or made by hand. A link already in the
-- Library isn't downloaded again, and a Playlist's link is what its
-- refresh fetches new items from.
ALTER TABLE tracks ADD COLUMN source_url TEXT CHECK (source_url <> '');
CREATE INDEX tracks_source_url ON tracks (source_url) WHERE source_url IS NOT NULL;

ALTER TABLE playlists ADD COLUMN source_url TEXT CHECK (source_url <> '');
CREATE INDEX playlists_source_url ON playlists (source_url) WHERE source_url IS NOT NULL;
