-- An Instance's channel can be given by ID instead of by path; when
-- channel_id is set, it wins.
ALTER TABLE instances ADD COLUMN channel_id TEXT NOT NULL DEFAULT '';
