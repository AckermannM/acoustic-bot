package sinusbot

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config is what the importer needs from SinusBot's config.ini.
type Config struct {
	// DataDir is SinusBot's own data directory. The importer reads a copy
	// of it instead, so this is only informative.
	DataDir string
	// ExternalFileBase is the external music folder, empty if unset.
	ExternalFileBase string
	// DatabaseKeys are keys that look like the settings of a database
	// backend other than SQLite, such as MySQL. 1.1f's config.ini has
	// none.
	DatabaseKeys []string
}

// ReadConfig reads the config.ini at path: TOML-like lines of
// Key = value, with [Section] headers.
func ReadConfig(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("SinusBot config: %w", err)
	}
	defer f.Close()
	var cfg Config
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			if looksLikeDatabase(section) {
				cfg.DatabaseKeys = append(cfg.DatabaseKeys, "["+section+"]")
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), unquote(strings.TrimSpace(value))
		if section != "" {
			if looksLikeDatabase(key) && !looksLikeDatabase(section) {
				cfg.DatabaseKeys = append(cfg.DatabaseKeys, section+"."+key)
			}
			continue
		}
		switch key {
		case "DataDir":
			cfg.DataDir = value
		case "ExternalFileBase":
			cfg.ExternalFileBase = value
		default:
			if looksLikeDatabase(key) {
				cfg.DatabaseKeys = append(cfg.DatabaseKeys, key)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return Config{}, fmt.Errorf("SinusBot config: %w", err)
	}
	return cfg, nil
}

func looksLikeDatabase(key string) bool {
	k := strings.ToLower(key)
	for _, s := range []string{"mysql", "database", "dsn", "dbhost", "dbtype", "dbdriver"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

func unquote(v string) string {
	if u, err := strconv.Unquote(v); err == nil {
		return u
	}
	return v
}
