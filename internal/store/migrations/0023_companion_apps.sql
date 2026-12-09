-- Companion App grants (Phase 2): what a User authorised an app to do for
-- them. kind is how it was authorised: paired through the device-code flow,
-- or a personal token the User created. scopes are its Scopes, separated by
-- spaces. all_instances is 1 for a grant that works on every Instance; 0
-- limits it to the Instances in app_grant_instances, so deleting the last of
-- them leaves it working nowhere rather than everywhere. Only the SHA-256 of
-- its token is kept. last_used_at is null until first used, and moves at
-- most once a minute. Times are Unix seconds.
CREATE TABLE app_grants (
    id            INTEGER PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name          TEXT    NOT NULL CHECK (name <> ''),
    kind          TEXT    NOT NULL CHECK (kind IN ('paired', 'personal')),
    scopes        TEXT    NOT NULL,
    all_instances INTEGER NOT NULL CHECK (all_instances IN (0, 1)),
    token_hash    BLOB    NOT NULL UNIQUE,
    created_at    INTEGER NOT NULL,
    last_used_at  INTEGER
) STRICT;

CREATE INDEX app_grants_user_id ON app_grants (user_id);

CREATE TABLE app_grant_instances (
    grant_id    INTEGER NOT NULL REFERENCES app_grants (id) ON DELETE CASCADE,
    instance_id INTEGER NOT NULL REFERENCES instances (id) ON DELETE CASCADE,
    PRIMARY KEY (grant_id, instance_id)
) STRICT;

CREATE INDEX app_grant_instances_instance_id ON app_grant_instances (instance_id);
