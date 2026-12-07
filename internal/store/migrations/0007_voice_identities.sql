-- Chat commands start with the Instance's command prefix.
ALTER TABLE instances ADD COLUMN command_prefix TEXT NOT NULL DEFAULT '!';

-- Voice identities: a User's identity on a Voice platform, such as a
-- TeamSpeak UID, so the bot recognises them in voice-server chat. A UID
-- belongs to at most one User; a User may have several (one per device).
CREATE TABLE voice_identities (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    uid        TEXT    NOT NULL UNIQUE CHECK (uid <> ''),
    created_at INTEGER NOT NULL
) STRICT;

CREATE INDEX voice_identities_user_id ON voice_identities (user_id);

-- Link codes: the web UI shows one to a User, who sends it to an Instance
-- in chat to link the Voice identity they send it from. One per User at a
-- time, single use. Only the SHA-256 of the code is kept.
CREATE TABLE link_codes (
    code_hash  BLOB    PRIMARY KEY,
    user_id    INTEGER NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
) STRICT;
