-- Residential Egresses (PRD 3.2). An Egress belongs to the User who paired
-- it and goes with them. Only the SHA-256 of its credential is kept, so a
-- copy of the database can't open a tunnel. last_seen_at is null until it
-- first connects; the byte counters are its traffic through the proxy.
-- Times are Unix seconds.
CREATE TABLE egresses (
    id              INTEGER PRIMARY KEY,
    owner_id        INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name            TEXT    NOT NULL CHECK (name <> ''),
    credential_hash BLOB    NOT NULL UNIQUE,
    created_at      INTEGER NOT NULL,
    last_seen_at    INTEGER,
    bytes_up        INTEGER NOT NULL DEFAULT 0,
    bytes_down      INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE INDEX egresses_owner_id ON egresses (owner_id);

-- One-time pairing tokens shown by Add egress, by their SHA-256. Pairing
-- deletes the token, so it can't be used twice.
CREATE TABLE egress_pairings (
    token_hash BLOB    PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       TEXT    NOT NULL CHECK (name <> ''),
    expires_at INTEGER NOT NULL
) STRICT;

CREATE INDEX egress_pairings_expires_at ON egress_pairings (expires_at);
