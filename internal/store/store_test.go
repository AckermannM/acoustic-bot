package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

func TestOpenMigratesANewDataDir(t *testing.T) {
	ctx := context.Background()
	dataDir := filepath.Join(t.TempDir(), "data")

	s, err := store.Open(ctx, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := os.Stat(filepath.Join(dataDir, "acoustic-bot.db")); err != nil {
		t.Errorf("database file not on the data volume: %v", err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Errorf("Ping: %v", err)
	}
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v < 1 {
		t.Errorf("schema version = %d, want migrations applied", v)
	}
}

func TestReopenKeepsTheSchema(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	first, err := store.Open(ctx, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	want, err := first.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := store.Open(ctx, dataDir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer second.Close()
	if got, _ := second.SchemaVersion(ctx); got != want {
		t.Errorf("schema version after reopen = %d, want %d", got, want)
	}
}

func TestOpenAcceptsARelativeDataDir(t *testing.T) {
	ctx := context.Background()
	t.Chdir(t.TempDir())

	s, err := store.Open(ctx, "data")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := os.Stat(filepath.Join("data", "acoustic-bot.db")); err != nil {
		t.Errorf("database file not in ./data: %v", err)
	}
}
