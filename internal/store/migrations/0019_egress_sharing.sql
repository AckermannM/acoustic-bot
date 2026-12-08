-- Egress sharing and abuse controls (PRD 3.2). A paused Egress carries no
-- new job.
ALTER TABLE egresses ADD COLUMN paused INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1));

-- An Egress's owner shares it with individual Users, never Roles or
-- Guests. A share's quota is per rolling day: at most max_downloads jobs
-- and max_mb MB (10^6 bytes) through the Egress; null is unlimited.
CREATE TABLE egress_shares (
    egress_id     INTEGER NOT NULL REFERENCES egresses (id) ON DELETE CASCADE,
    user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    max_downloads INTEGER CHECK (max_downloads > 0),
    max_mb        INTEGER CHECK (max_mb > 0),
    created_at    INTEGER NOT NULL,
    PRIMARY KEY (egress_id, user_id)
) STRICT;

CREATE INDEX egress_shares_user_id ON egress_shares (user_id);

-- The usage log: one row per yt-dlp job through an Egress, kept 30 days.
-- who is the User's username, or what the job was for when no User asked
-- (such as the yt-dlp update's check), as it was then; user_id is null
-- for that, and once the User is deleted. bytes grows when the job ends.
CREATE TABLE egress_uses (
    id        INTEGER PRIMARY KEY,
    egress_id INTEGER NOT NULL REFERENCES egresses (id) ON DELETE CASCADE,
    user_id   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    who       TEXT    NOT NULL,
    url       TEXT    NOT NULL,
    at        INTEGER NOT NULL,
    bytes     INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE INDEX egress_uses_egress_id_at ON egress_uses (egress_id, at);
CREATE INDEX egress_uses_at ON egress_uses (at);
