-- The activity log (PRD 4.9): who did what. actor is who did it as they
-- were called then, so an entry outlives its User; user_id is cleared when
-- the User is deleted. subject and instance name what it was done to and
-- where, as they were called then ('' for none). Times are Unix seconds.
CREATE TABLE activity (
    id       INTEGER PRIMARY KEY,
    at       INTEGER NOT NULL,
    user_id  INTEGER REFERENCES users (id) ON DELETE SET NULL,
    actor    TEXT    NOT NULL,
    action   TEXT    NOT NULL,
    subject  TEXT    NOT NULL DEFAULT '',
    instance TEXT    NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX activity_at ON activity (at);
