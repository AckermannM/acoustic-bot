package sinusbottest

// The schema observed in SinusBot 1.1f's databases (user_version 8), with
// the same tables, columns, declared types and constraints, so SQLite
// reports the same table_info for them. Columns SinusBot added later by
// ALTER TABLE come last, as they do there.

const globalSchema = `CREATE TABLE bots (
	uuid       STRING PRIMARY KEY ON CONFLICT IGNORE,
	config     TEXT NOT NULL,
	created    DATETIME NOT NULL,
	lastchange DATETIME NOT NULL
)`

var botSchema = []string{
	`CREATE TABLE instances (
		uuid         STRING PRIMARY KEY ON CONFLICT IGNORE,
		config       TEXT NOT NULL,
		created      DATETIME NOT NULL,
		createdby    STRING NOT NULL,
		lastchange   DATETIME NOT NULL,
		lastchangeby STRING NOT NULL
	)`,
	`CREATE TABLE playlists (
		uuid      STRING PRIMARY KEY ON CONFLICT IGNORE,
		name      STRING NOT NULL,
		created   DATETIME NOT NULL,
		createdby STRING NOT NULL,
		source    STRING
	)`,
	`CREATE TABLE storage_files (
		uuid      STRING PRIMARY KEY ON CONFLICT IGNORE,
		artist    STRING NOT NULL,
		title     STRING NOT NULL,
		album     STRING NOT NULL,
		trackinfo STRING NOT NULL,
		created   DATETIME NOT NULL,
		createdby STRING NOT NULL,
		type      STRING NOT NULL DEFAULT('file'),
		playcount INT NOT NULL DEFAULT(0),
		size      INT NOT NULL DEFAULT(0),
		extradata STRING NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE rules (
		uuid     STRING PRIMARY KEY ON CONFLICT IGNORE,
		instance STRING NOT NULL,
		data     STRING NOT NULL
	)`,
	`CREATE TABLE licenses (
		uuid        STRING PRIMARY KEY ON CONFLICT IGNORE,
		licensedata STRING NOT NULL,
		created     DATETIME NOT NULL,
		createdby   STRING NOT NULL
	)`,
	`CREATE TABLE scriptdata (
		uuid    STRING NOT NULL,
		keyname STRING NOT NULL,
		data    BLOB NOT NULL,
		meta    STRING,
		PRIMARY KEY (uuid, keyname)
	)`,
	`CREATE INDEX rul_instance ON rules (instance)`,
	`CREATE TABLE users (
		uuid            STRING PRIMARY KEY ON CONFLICT IGNORE,
		tsuid           STRING UNIQUE ON CONFLICT IGNORE,
		tsgid           INT DEFAULT(NULL) UNIQUE ON CONFLICT IGNORE,
		name            STRING NOT NULL UNIQUE ON CONFLICT IGNORE,
		locked          INTEGER NOT NULL DEFAULT(0),
		salt            STRING NOT NULL,
		password        STRING NOT NULL,
		passwordchanged DATETIME,
		privileges      INTEGER NOT NULL DEFAULT (0),
		created         DATETIME NOT NULL,
		createdby       STRING NOT NULL,
		lastchange      DATETIME NOT NULL,
		lastchangeby    STRING NOT NULL,
		lastlogin       DATETIME,
		isadmin         INTEGER NOT NULL DEFAULT(0),
		groupid         STRING NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE clientcache (
		serveruuid STRING NOT NULL,
		clientuuid STRING NOT NULL,
		clientdbid STRING NOT NULL,
		clientnick STRING NOT NULL,
		clientdata STRING,
		created    DATETIME NOT NULL,
		lastchange DATETIME NOT NULL,
		PRIMARY KEY (serveruuid, clientuuid)
	)`,
	`CREATE TABLE playlists_files (
		playlist  STRING NOT NULL,
		file      STRING,
		url       STRING,
		artist    STRING,
		title     STRING,
		album     STRING,
		trackinfo STRING,
		position  INTEGER
	)`,
	// The legacy Library table, empty in 1.1f.
	`CREATE TABLE files (
		uuid      STRING PRIMARY KEY ON CONFLICT IGNORE,
		artist    STRING NOT NULL,
		title     STRING NOT NULL,
		album     STRING NOT NULL,
		trackinfo STRING NOT NULL,
		created   DATETIME NOT NULL,
		createdby STRING NOT NULL
	)`,
	`CREATE INDEX plf_playlist ON playlists_files (playlist)`,
	`CREATE INDEX plf_file ON playlists_files (file)`,
}
