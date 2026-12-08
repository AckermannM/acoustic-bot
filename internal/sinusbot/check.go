package sinusbot

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strings"
)

// ObservedUserVersion is the bot database's PRAGMA user_version on
// SinusBot 1.1f, the version the importer was built against.
const ObservedUserVersion = 8

// observedColumns are the bot database's tables and columns at
// user_version 8, as PRAGMA table_info reports them.
var observedColumns = map[string][]column{
	"instances": cols("uuid STRING", "config TEXT", "created DATETIME", "createdby STRING",
		"lastchange DATETIME", "lastchangeby STRING"),
	"playlists": cols("uuid STRING", "name STRING", "created DATETIME", "createdby STRING",
		"source STRING"),
	"storage_files": cols("uuid STRING", "artist STRING", "title STRING", "album STRING",
		"trackinfo STRING", "created DATETIME", "createdby STRING", "type STRING",
		"playcount INT", "size INT", "extradata STRING"),
	"rules":      cols("uuid STRING", "instance STRING", "data STRING"),
	"licenses":   cols("uuid STRING", "licensedata STRING", "created DATETIME", "createdby STRING"),
	"scriptdata": cols("uuid STRING", "keyname STRING", "data BLOB", "meta STRING"),
	"users": cols("uuid STRING", "tsuid STRING", "tsgid INT", "name STRING", "locked INTEGER",
		"salt STRING", "password STRING", "passwordchanged DATETIME", "privileges INTEGER",
		"created DATETIME", "createdby STRING", "lastchange DATETIME", "lastchangeby STRING",
		"lastlogin DATETIME", "isadmin INTEGER", "groupid STRING"),
	"clientcache": cols("serveruuid STRING", "clientuuid STRING", "clientdbid STRING",
		"clientnick STRING", "clientdata STRING", "created DATETIME", "lastchange DATETIME"),
	"playlists_files": cols("playlist STRING", "file STRING", "url STRING", "artist STRING",
		"title STRING", "album STRING", "trackinfo STRING", "position INTEGER"),
	"files": cols("uuid STRING", "artist STRING", "title STRING", "album STRING",
		"trackinfo STRING", "created DATETIME", "createdby STRING"),
}

// observedGlobalColumns is global.sqlite's one table.
var observedGlobalColumns = map[string][]column{
	"bots": cols("uuid STRING", "config TEXT", "created DATETIME", "lastchange DATETIME"),
}

func cols(defs ...string) []column {
	out := make([]column, len(defs))
	for i, d := range defs {
		name, typ, _ := strings.Cut(d, " ")
		out[i] = column{name: name, typ: typ}
	}
	return out
}

// Table is one table and its row count.
type Table struct {
	Name string
	Rows int
}

// Report is what Check found.
type Report struct {
	// Backend is the database backend; the importer reads only "sqlite".
	Backend string
	DataDir string
	BotID   string
	BotDB   string
	// UserVersion is the bot database's PRAGMA user_version.
	UserVersion int
	// Tables are the bot database's tables, in creation order.
	Tables []Table
	// GlobalTables are global.sqlite's tables, if it exists.
	GlobalTables []Table
	// ExternalFileBase is the external music folder config.ini names,
	// empty if none.
	ExternalFileBase string
	// Drift lists every difference from the observed v8 schema and
	// anything else the importer would trip over.
	Drift []string
}

// Check compares the SinusBot data directory dataDir and its config.ini
// at configPath with the observed v8 schema. It only reads.
func Check(ctx context.Context, dataDir, configPath string) (Report, error) {
	cfg, err := ReadConfig(configPath)
	if err != nil {
		return Report{}, err
	}
	src, err := Open(dataDir)
	if err != nil {
		return Report{}, err
	}
	defer src.Close()

	r := Report{
		Backend:          "sqlite",
		DataDir:          dataDir,
		BotID:            src.BotID,
		BotDB:            src.BotDB,
		ExternalFileBase: cfg.ExternalFileBase,
	}
	for _, k := range cfg.DatabaseKeys {
		r.Drift = append(r.Drift, fmt.Sprintf("config.ini sets %s: SinusBot may use another database backend than SQLite, which the importer can't read", k))
	}
	if err := src.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&r.UserVersion); err != nil {
		return r, fmt.Errorf("read %s: %w", src.BotDB, err)
	}
	if r.UserVersion != ObservedUserVersion {
		r.Drift = append(r.Drift, fmt.Sprintf("user_version is %d, not %d", r.UserVersion, ObservedUserVersion))
	}
	var drift []string
	if r.Tables, drift, err = checkDB(ctx, src.db, observedColumns, ""); err != nil {
		return r, fmt.Errorf("read %s: %w", src.BotDB, err)
	}
	r.Drift = append(r.Drift, drift...)
	if src.global == nil {
		r.Drift = append(r.Drift, "db/global.sqlite is missing")
	} else {
		if r.GlobalTables, drift, err = checkDB(ctx, src.global, observedGlobalColumns, "global.sqlite: "); err != nil {
			return r, fmt.Errorf("read global.sqlite: %w", err)
		}
		r.Drift = append(r.Drift, drift...)
	}
	rows := map[string]int{}
	for _, t := range r.Tables {
		rows[t.Name] = t.Rows
	}
	if rows["files"] > 0 {
		r.Drift = append(r.Drift, fmt.Sprintf("the legacy files table has %d rows (empty in 1.1f): an older Library layout", rows["files"]))
	}
	return r, nil
}

// checkDB counts db's tables and lists how its schema differs from want.
func checkDB(ctx context.Context, db *sql.DB, want map[string][]column, prefix string) ([]Table, []string, error) {
	have, order, err := schema(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	var tables []Table
	var drift []string
	for _, name := range order {
		n, err := countRows(ctx, db, name)
		if err != nil {
			return nil, nil, err
		}
		tables = append(tables, Table{Name: name, Rows: n})
		if _, ok := want[name]; !ok {
			drift = append(drift, fmt.Sprintf("%sunexpected table %s", prefix, name))
		}
	}
	for _, name := range sortedKeys(want) {
		cols, ok := have[name]
		if !ok {
			drift = append(drift, fmt.Sprintf("%stable %s is missing", prefix, name))
			continue
		}
		drift = append(drift, diffColumns(prefix+"table "+name, want[name], cols)...)
	}
	return tables, drift, nil
}

func diffColumns(what string, want, have []column) []string {
	var drift []string
	haveType := map[string]string{}
	for _, c := range have {
		haveType[c.name] = c.typ
	}
	wantType := map[string]string{}
	for _, c := range want {
		wantType[c.name] = c.typ
		t, ok := haveType[c.name]
		switch {
		case !ok:
			drift = append(drift, fmt.Sprintf("%s: column %s is missing", what, c.name))
		case !strings.EqualFold(t, c.typ):
			drift = append(drift, fmt.Sprintf("%s: column %s is %s, not %s", what, c.name, t, c.typ))
		}
	}
	for _, c := range have {
		if _, ok := wantType[c.name]; !ok {
			drift = append(drift, fmt.Sprintf("%s: unexpected column %s %s", what, c.name, c.typ))
		}
	}
	return drift
}

// WriteText prints r for an Owner.
func (r Report) WriteText(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "SinusBot data:    %s\n", r.DataDir)
	fmt.Fprintf(&b, "Backend:          %s\n", r.Backend)
	fmt.Fprintf(&b, "Bot:              %s\n", r.BotID)
	fmt.Fprintf(&b, "user_version:     %d (observed: %d)\n", r.UserVersion, ObservedUserVersion)
	ext := r.ExternalFileBase
	if ext == "" {
		ext = "(none)"
	}
	fmt.Fprintf(&b, "ExternalFileBase: %s\n", ext)
	fmt.Fprintf(&b, "\nTables in db/%s.sqlite:\n", r.BotID)
	writeTables(&b, r.Tables)
	if r.GlobalTables != nil {
		b.WriteString("\nTables in db/global.sqlite:\n")
		writeTables(&b, r.GlobalTables)
	}
	if len(r.Drift) == 0 {
		b.WriteString("\nSchema matches the observed v8 schema.\n")
	} else {
		fmt.Fprintf(&b, "\nDrift from the observed v8 schema (%d):\n", len(r.Drift))
		for _, d := range r.Drift {
			fmt.Fprintf(&b, "  - %s\n", d)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func writeTables(b *strings.Builder, tables []Table) {
	width := 0
	for _, t := range tables {
		width = max(width, len(t.Name))
	}
	for _, t := range tables {
		fmt.Fprintf(b, "  %-*s %d rows\n", width, t.Name, t.Rows)
	}
}
