package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/micho0x/huntroom/internal/store"
	"github.com/micho0x/huntroom/internal/ui"
)

func TestCobraHelpFlagsDoNotNeedATerminal(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"topics", "--help"}} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			s, err := store.NewAt(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			app := New(s, ui.New(bytes.NewReader(nil), &stdout), &stdout, &stderr)
			if code := app.Execute(context.Background(), args); code != 0 {
				t.Fatalf("exit code = %d; stderr=%s", code, stderr.String())
			}
			if !strings.Contains(stdout.String(), "Usage:") {
				t.Fatalf("help output missing usage: %q", stdout.String())
			}
		})
	}
}
