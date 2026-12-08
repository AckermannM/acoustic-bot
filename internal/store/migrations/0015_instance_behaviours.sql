-- How an Instance behaves in its channel (PRD 4.2): the volumes music
-- ducks to while others talk and while a Sound plays, in percent of its
-- volume; what it does while alone in its channel; the Voice identity of
-- the client it follows, '' for none; whether a move makes the channel
-- its default; and whether it comes back after a server kick.
ALTER TABLE instances ADD COLUMN talk_duck_volume INTEGER NOT NULL DEFAULT 50 CHECK (talk_duck_volume BETWEEN 0 AND 100);
ALTER TABLE instances ADD COLUMN sound_duck_volume INTEGER NOT NULL DEFAULT 30 CHECK (sound_duck_volume BETWEEN 0 AND 100);
ALTER TABLE instances ADD COLUMN alone_mode TEXT NOT NULL DEFAULT 'off' CHECK (alone_mode IN ('off', 'mute', 'stop'));
ALTER TABLE instances ADD COLUMN follow_uid TEXT NOT NULL DEFAULT '';
ALTER TABLE instances ADD COLUMN remember_channel INTEGER NOT NULL DEFAULT 0 CHECK (remember_channel IN (0, 1));
ALTER TABLE instances ADD COLUMN return_after_kick INTEGER NOT NULL DEFAULT 1 CHECK (return_after_kick IN (0, 1));
