package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAtomicStoreFilesArePrivateAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := NewAt(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.SetupComplete = true
	cfg.APIID = 123
	cfg.APIHash = "0123456789abcdef0123456789abcdef"
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.APIID != cfg.APIID || loaded.APIHash != cfg.APIHash || !loaded.SetupComplete {
		t.Fatalf("unexpected config: %#v", loaded)
	}
	info, err := os.Stat(s.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("config mode = %o, want 600", got)
	}
	info, err = os.Stat(s.Dir())
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Fatalf("directory mode = %o, want 700", got)
	}
}

func TestSaveRoomAndCaseInsensitiveLookup(t *testing.T) {
	s, err := NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	room := RoomRecord{Name: "Acme", Status: "incomplete", Topics: map[string]int{"Leads": 3}, CreatedAt: time.Now()}
	if err := s.SaveRoom(room); err != nil {
		t.Fatal(err)
	}
	key, got, err := s.FindRoom("acme")
	if err != nil {
		t.Fatal(err)
	}
	if key != "Acme" || got.Topics["Leads"] != 3 {
		t.Fatalf("unexpected room: %q %#v", key, got)
	}
	room.Name = "acme"
	room.ChatID = -1000000000042
	if err := s.SaveRoom(room); err != nil {
		t.Fatal(err)
	}
	rooms, err := s.LoadRooms()
	if err != nil {
		t.Fatal(err)
	}
	if len(rooms) != 1 || rooms["acme"].ChatID != -1000000000042 {
		t.Fatalf("case-insensitive replacement did not replace existing record: %#v", rooms)
	}
}

func TestEmptyJSONAndSchemaValidationAndLockPermissions(t *testing.T) {
	s, err := NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.ConfigPath(), []byte("   "), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadConfig(); err == nil || errors.Is(err, io.EOF) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("empty config error = %v, want io.ErrUnexpectedEOF (not io.EOF)", err)
	}
	if err := os.WriteFile(s.ConfigPath(), []byte(`{"schema_version": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadConfig(); err == nil || !strings.Contains(err.Error(), "unsupported config schema version 99") {
		t.Fatalf("unsupported schema error = %v", err)
	}
	if err := s.Lock(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Unlock() }()
	info, err := os.Stat(s.lock.Path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("lock file mode: info=%v err=%v", info, err)
	}
}
