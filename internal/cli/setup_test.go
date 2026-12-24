package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/gotd/td/tgerr"
	"github.com/micho0x/huntroom/internal/room"
	"github.com/micho0x/huntroom/internal/store"
	"github.com/micho0x/huntroom/internal/telegram"
	"github.com/micho0x/huntroom/internal/ui"
)

func TestCommandExitCodes(t *testing.T) {
	if commandExitCode(nil) != 0 || commandExitCode(io.EOF) != 0 || commandExitCode(context.Canceled) != 0 {
		t.Fatal("success, EOF, and cancellation should exit with 0")
	}
	if commandExitCode(context.DeadlineExceeded) != 1 {
		t.Fatal("ordinary errors should exit with 1")
	}
	pending := &room.PendingError{Room: store.RoomRecord{Name: "acme"}, Pending: []string{"folder"}}
	if commandExitCode(pending) != 2 {
		t.Fatal("pending room should exit with 2")
	}
}

func TestValidateAPICredentials(t *testing.T) {
	if got, err := ValidateAPIID(" 123 "); err != nil || got != 123 {
		t.Fatalf("ValidateAPIID = %d, %v", got, err)
	}
	for _, value := range []string{"", "0", "-1", "1x"} {
		if _, err := ValidateAPIID(value); err == nil {
			t.Errorf("ValidateAPIID(%q) unexpectedly succeeded", value)
		}
	}
	valid := "0123456789abcdef0123456789ABCDEF"
	if got, err := ValidateAPIHash(valid); err != nil || got != valid {
		t.Fatalf("ValidateAPIHash = %q, %v", got, err)
	}
	for _, value := range []string{"", "0123456789abcdef", "0123456789abcdef0123456789abcdeg"} {
		if _, err := ValidateAPIHash(value); err == nil {
			t.Errorf("ValidateAPIHash(%q) unexpectedly succeeded", value)
		}
	}
	if !validPhone("+1 (555) 123-4567") || normalizePhone("+1 (555) 123-4567") != "+15551234567" {
		t.Fatal("phone number normalization failed")
	}
	if validPhone("5551234567") || validPhone("+12") {
		t.Fatal("invalid phone number was accepted")
	}
}

func TestFriendlyCausePreservesContextAndTranslatesErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want []string
	}{
		{
			name: "wrapped not found",
			err:  fmt.Errorf("room %q: %w", "acme", store.ErrNotFound),
			want: []string{`room "acme"`, "not found"},
		},
		{
			name: "wrapped flood wait",
			err:  fmt.Errorf("create topic %q: %w", "Leads", tgerr.New(420, "FLOOD_WAIT_120")),
			want: []string{`create topic "Leads"`, "120 seconds"},
		},
		{
			name: "wrapped premium flood wait",
			err:  fmt.Errorf("create topic %q: %w", "Alerts", tgerr.New(420, "FLOOD_PREMIUM_WAIT_90")),
			want: []string{`create topic "Alerts"`, "90 seconds"},
		},
		{
			name: "fresh change admins forbidden",
			err:  fmt.Errorf("promote bot @mybot: %w", tgerr.New(400, "FRESH_CHANGE_ADMINS_FORBIDDEN")),
			want: []string{"promote bot @mybot", "recently changed administrator rights"},
		},
		{
			name: "wrapped needs terminal",
			err:  fmt.Errorf("setup: %w", ui.ErrNeedsTerminal),
			want: []string{"setup:", "stdin is not a terminal"},
		},
		{
			name: "session revoked",
			err:  fmt.Errorf("%w (%v)", telegram.ErrSessionRevoked, tgerr.New(401, "SESSION_REVOKED")),
			want: []string{"revoked and has been removed", "SESSION_REVOKED"},
		},
		{
			name: "joined errors",
			err:  errors.Join(fmt.Errorf("invite bot @a: %w", telegram.ErrBotNoChats), fmt.Errorf("folder: %w", ui.ErrNeedsTerminal)),
			want: []string{"invite bot @a:", "/setjoingroups", "folder:", "stdin is not a terminal"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := friendlyCause(tc.err)
			for _, sub := range tc.want {
				if !strings.Contains(got, sub) {
					t.Errorf("friendlyCause(%v) = %q, missing %q", tc.err, got, sub)
				}
			}
		})
	}
}

func TestSetupRerunFailurePreservesExistingConfig(t *testing.T) {
	s, err := store.NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	initial := store.Config{
		SetupComplete: true,
		APIID:         123,
		APIHash:       "0123456789abcdef0123456789abcdef",
		BotRights:     "full",
		Folder:        store.FolderConfig{ID: 2, Title: "Research"},
		DefaultTopics: []string{"Leads"},
	}
	if err := s.SaveConfig(initial); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	app := New(s, ui.NewForTest(strings.NewReader("\n\n"), &out), &out, &errOut)
	app.RunnerFactory = func(int, string, string) telegram.Runner {
		return failingRunner{err: errors.New("login failed")}
	}
	if err := app.setupWizard(context.Background()); err == nil {
		t.Fatal("expected setupWizard to fail")
	}
	if !strings.Contains(out.String(), "https://my.telegram.org/apps") {
		t.Fatalf("setup output missing my.telegram.org URL: %s", out.String())
	}
	loaded, err := s.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.SetupComplete || loaded.APIID != 123 || loaded.Folder.ID != 2 {
		t.Fatalf("existing config was damaged on failed rerun: %#v", loaded)
	}
}

func TestSetupPrompterTrimsCode(t *testing.T) {
	var out bytes.Buffer
	p := setupPrompter{ui: ui.NewForTest(strings.NewReader("  12345  \n"), &out)}
	code, err := p.Code(context.Background(), "+15551234567")
	if err != nil || code != "12345" {
		t.Fatalf("Code = %q, %v", code, err)
	}
}

func TestFormatBotLabel(t *testing.T) {
	if got := formatBotLabel(&store.BotConfig{ID: 99, Username: "huntbot"}); got != "@huntbot" {
		t.Fatalf("formatBotLabel with username = %q", got)
	}
	if got := formatBotLabel(&store.BotConfig{ID: 99}); got != "ID 99" {
		t.Fatalf("formatBotLabel without username = %q", got)
	}
}

func TestLogoutCancellationKeepsSession(t *testing.T) {
	s, err := store.NewAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveConfig(store.Config{
		SetupComplete: true,
		APIID:         123,
		APIHash:       "0123456789abcdef0123456789abcdef",
	}); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	app := New(s, ui.NewForTest(bytes.NewReader(nil), &out), &out, &errOut)
	app.RunnerFactory = func(int, string, string) telegram.Runner {
		return failingRunner{err: context.Canceled}
	}
	if code := app.Execute(context.Background(), []string{"logout"}); code != 0 {
		t.Fatalf("exit code = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "local session file was kept") {
		t.Fatalf("missing cancellation message: %s", out.String())
	}
}

type failingRunner struct{ err error }

func (f failingRunner) Run(context.Context, bool, telegram.AuthPrompter, func(context.Context, telegram.API) error) error {
	return f.err
}

func (f failingRunner) Logout(context.Context) error { return f.err }
