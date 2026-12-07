-- Host settings set from the web UI (SMTP, retention, yt-dlp channel, ...),
-- one row per setting. Values are JSON.
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;
