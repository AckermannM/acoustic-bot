-- Roles: named sets of Permissions, handed out through Grants (PRD
-- section 2). shipped names the four Roles every Host starts with (admin,
-- curator, listener, guest); they can be edited but not deleted. Permission
-- names are access.Permission values. Times are Unix seconds.
CREATE TABLE roles (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    shipped    TEXT    UNIQUE,
    created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE role_permissions (
    role_id    INTEGER NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    permission TEXT    NOT NULL,
    PRIMARY KEY (role_id, permission)
) STRICT, WITHOUT ROWID;

-- Grants give a Role to exactly one of a User, a TS server group on a named
-- Voice server, or the Guests; Host-wide when instance_id is NULL, else for
-- that Instance. voice_server is normalised (access.NormaliseVoiceServer).
CREATE TABLE grants (
    id           INTEGER PRIMARY KEY,
    role_id      INTEGER NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    user_id      INTEGER REFERENCES users (id) ON DELETE CASCADE,
    voice_server TEXT,
    server_group INTEGER,
    guests       INTEGER NOT NULL DEFAULT 0 CHECK (guests IN (0, 1)),
    instance_id  INTEGER REFERENCES instances (id) ON DELETE CASCADE,
    created_at   INTEGER NOT NULL,
    CHECK ((user_id IS NOT NULL) + (server_group IS NOT NULL) + guests = 1),
    CHECK ((server_group IS NULL) = (voice_server IS NULL)),
    CHECK (voice_server IS NULL OR voice_server <> '')
) STRICT;

CREATE UNIQUE INDEX grants_unique ON grants (
    role_id, ifnull(user_id, 0), ifnull(voice_server, ''), ifnull(server_group, -1), guests, ifnull(instance_id, 0)
);
CREATE INDEX grants_user_id ON grants (user_id);
CREATE INDEX grants_instance_id ON grants (instance_id);

-- The shipped Roles, with the Permissions of PRD section 2.
INSERT INTO roles (name, shipped, created_at) VALUES
    ('Admin', 'admin', unixepoch()),
    ('Curator', 'curator', unixepoch()),
    ('Listener', 'listener', unixepoch()),
    ('Guest', 'guest', unixepoch());

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.value FROM roles r, json_each('[
    "library.view", "library.add", "library.edit.own", "library.edit.any",
    "library.delete.own", "library.delete.any", "library.folders",
    "links.stream", "links.download",
    "playlists.create", "playlists.edit.own", "playlists.edit.any",
    "playlists.delete.own", "playlists.delete.any",
    "playback.control", "queue.add", "queue.add_front", "queue.manage.own",
    "queue.manage.any", "sounds.play",
    "sounds.manage",
    "instance.connect", "instance.settings",
    "instances.manage", "users.manage", "roles.manage", "host.settings", "egress.pair",
    "companion.authorise"
]') p WHERE r.shipped = 'admin';

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.value FROM roles r, json_each('[
    "library.view", "library.add", "library.edit.own", "library.delete.own",
    "playlists.create", "playlists.edit.own", "playlists.delete.own",
    "playback.control", "queue.add", "queue.add_front", "queue.manage.own",
    "queue.manage.any", "sounds.play",
    "instance.connect", "links.stream", "links.download", "sounds.manage",
    "companion.authorise"
]') p WHERE r.shipped = 'curator';

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.value FROM roles r, json_each('[
    "library.view", "queue.add", "queue.manage.own", "sounds.play",
    "links.stream", "companion.authorise"
]') p WHERE r.shipped = 'listener';

-- Guests get the Guest Role everywhere until an Admin changes that.
INSERT INTO grants (role_id, guests, created_at)
SELECT id, 1, unixepoch() FROM roles WHERE shipped = 'guest';
