-- A User's email address, set only once confirmed through a link sent to
-- it, and used only for password resets and invites. One User per
-- address, regardless of case.
ALTER TABLE users ADD COLUMN email TEXT COLLATE NOCASE;
CREATE UNIQUE INDEX users_email ON users (email) WHERE email IS NOT NULL;

-- An address a User asked for, waiting for its confirmation link to be
-- opened. One per User at a time. Only the SHA-256 of the token is kept.
CREATE TABLE email_confirmations (
    token_hash BLOB    PRIMARY KEY,
    user_id    INTEGER NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    email      TEXT    NOT NULL,
    expires_at INTEGER NOT NULL
) STRICT;

-- One-time password-reset links. One per User at a time: issuing another
-- replaces it. Only the SHA-256 of the token is kept.
CREATE TABLE password_resets (
    token_hash BLOB    PRIMARY KEY,
    user_id    INTEGER NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
) STRICT;

-- Invites, by link or by email, each good for one new User. An invite
-- goes once used. Only the SHA-256 of the token is kept.
CREATE TABLE invites (
    id         INTEGER PRIMARY KEY,
    token_hash BLOB    NOT NULL UNIQUE,
    email      TEXT,
    created_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
) STRICT;
