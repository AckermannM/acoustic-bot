-- Instances: one bot identity each, connected to one Voice server.
-- identity_secret is the exported Voice-platform identity, private key
-- included; like the passwords it never leaves the Host through the API.
-- connected is whether a User wants the Instance connected, so that it
-- comes back after a restart. Times are Unix seconds.
CREATE TABLE instances (
    id               INTEGER PRIMARY KEY,
    name             TEXT    NOT NULL,
    nickname         TEXT    NOT NULL,
    server_address   TEXT    NOT NULL,
    server_password  TEXT    NOT NULL DEFAULT '',
    channel          TEXT    NOT NULL DEFAULT '',
    channel_password TEXT    NOT NULL DEFAULT '',
    identity_secret  TEXT    NOT NULL,
    identity_public  TEXT    NOT NULL DEFAULT '',
    connected        INTEGER NOT NULL DEFAULT 0 CHECK (connected IN (0, 1)),
    created_at       INTEGER NOT NULL
) STRICT;
