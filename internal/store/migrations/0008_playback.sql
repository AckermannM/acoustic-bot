-- How often each Track has started playing, on any Instance.
ALTER TABLE tracks ADD COLUMN play_count INTEGER NOT NULL DEFAULT 0;

-- Whether an Instance announces each Track it starts in its channel's
-- chat, and whether it shows it in its own description on the Voice
-- server.
ALTER TABLE instances ADD COLUMN now_playing_chat INTEGER NOT NULL DEFAULT 0 CHECK (now_playing_chat IN (0, 1));
ALTER TABLE instances ADD COLUMN now_playing_description INTEGER NOT NULL DEFAULT 0 CHECK (now_playing_description IN (0, 1));
