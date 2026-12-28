-- A Voice identity is an account on one Voice platform (voice.PlatformID)
-- and, where each installation has accounts of its own, on one installation,
-- by its normalised address; '' on TeamSpeak 3, whose UIDs are the same on
-- every server. The same UID elsewhere is somebody else, so it is unique
-- only together with those. The ones from before are TeamSpeak 3.
CREATE TABLE voice_identities_new (
    id             INTEGER PRIMARY KEY,
    user_id        INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    voice_platform TEXT    NOT NULL CHECK (voice_platform <> ''),
    installation   TEXT    NOT NULL,
    uid            TEXT    NOT NULL CHECK (uid <> ''),
    created_at     INTEGER NOT NULL,
    UNIQUE (voice_platform, installation, uid)
) STRICT;

INSERT INTO voice_identities_new (id, user_id, voice_platform, installation, uid, created_at)
SELECT id, user_id, 'teamspeak3', '', uid, created_at FROM voice_identities;

DROP TABLE voice_identities;
ALTER TABLE voice_identities_new RENAME TO voice_identities;
CREATE INDEX voice_identities_user_id ON voice_identities (user_id);
