-- Users who sign in to the web UI. Usernames are unique regardless of case.
-- password_hash is an argon2id PHC string (internal/password). Times are
-- Unix seconds.
CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    username      TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    password_hash TEXT    NOT NULL,
    owner         INTEGER NOT NULL DEFAULT 0 CHECK (owner IN (0, 1)),
    created_at    INTEGER NOT NULL
) STRICT;

-- Web UI sign-in sessions. Only the SHA-256 of the session token is kept, so
-- a copy of the database can't be used to sign in.
CREATE TABLE sessions (
    token_hash BLOB    PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
) STRICT;

CREATE INDEX sessions_user_id ON sessions (user_id);
CREATE INDEX sessions_expires_at ON sessions (expires_at);
