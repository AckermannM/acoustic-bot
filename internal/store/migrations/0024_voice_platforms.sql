-- Every Instance has a Voice platform (voice.PlatformID), fixed when it is
-- created; those from before are TeamSpeak 3.
ALTER TABLE instances ADD COLUMN voice_platform TEXT NOT NULL DEFAULT 'teamspeak3' CHECK (voice_platform <> '');

-- A server-group Grant names the Voice platform its voice_server is on, so
-- that it never matches an Instance of another; NULL for other Grants.
ALTER TABLE grants ADD COLUMN voice_platform TEXT;
UPDATE grants SET voice_platform = 'teamspeak3' WHERE server_group IS NOT NULL;
