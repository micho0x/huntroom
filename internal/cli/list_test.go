package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/micho0x/huntroom/internal/room"
	"github.com/micho0x/huntroom/internal/store"
	"github.com/micho0x/huntroom/internal/ui"
)

func TestListJSONShape(t *testing.T) {
	s, err := store.NewAt(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRoom(store.RoomRecord{
		Name: "acme", ChatID: -1001234567890, Status: room.StatusComplete,
		Topics: map[string]int{"Leads": 3, "Alerts": 5, "Findings": 9},
	}); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	app := New(s, ui.New(bytes.NewReader(nil), &stdout), &stdout, &stderr)
	if code := app.Execute(context.Background(), []string{"list", "--json"}); code != 0 {
		t.Fatalf("exit code = %d, stderr=%s", code, stderr.String())
	}
	var output map[string]map[string]json.RawMessage
	if err := json.Unmarshal(stdout.Bytes(), &output); err != nil {
		t.Fatalf("invalid JSON %q: %v", stdout.String(), err)
	}
	entry, ok := output["acme"]
	if !ok || len(output) != 1 {
		t.Fatalf("JSON keys = %#v", output)
	}
	if len(entry) != 3 {
		t.Fatalf("entry keys = %#v, want only chat_id/status/topics", entry)
	}
	var chatID int64
	if err := json.Unmarshal(entry["chat_id"], &chatID); err != nil || chatID != -1001234567890 {
		t.Fatalf("chat_id = %d, %v", chatID, err)
	}
	var status string
	if err := json.Unmarshal(entry["status"], &status); err != nil || status != "complete" {
		t.Fatalf("status = %q, %v", status, err)
	}
	var topics map[string]int
	if err := json.Unmarshal(entry["topics"], &topics); err != nil || topics["Findings"] != 9 {
		t.Fatalf("topics = %#v, %v", topics, err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
	if info, err := os.Stat(s.RoomsPath()); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("rooms file mode: info=%v err=%v", info, err)
	}
}

func TestListJSONEmptyRoomsAndCorruptedRoomsFile(t *testing.T) {
	s, err := store.NewAt(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	app := New(s, ui.New(bytes.NewReader(nil), &stdout), &stdout, &stderr)
	if code := app.Execute(context.Background(), []string{"list", "--json"}); code != 0 {
		t.Fatalf("empty rooms exit code = %d, stderr=%s", code, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "{}" {
		t.Fatalf("empty rooms JSON = %q, want {}", stdout.String())
	}

	if err := os.WriteFile(s.RoomsPath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := app.Execute(context.Background(), []string{"list", "--json"}); code != 1 {
		t.Fatalf("empty file exit code = %d, want 1 (stdout=%q stderr=%q)", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "read rooms:") || !strings.Contains(stderr.String(), "empty JSON file") {
		t.Fatalf("unexpected stderr for empty rooms file: %q", stderr.String())
	}
}
