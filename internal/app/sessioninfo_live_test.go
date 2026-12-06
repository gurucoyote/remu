package app

import (
	"testing"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

// Without metadata — the forwarded-socket case — the live status alone must
// still describe the session, including the facts that used to come from the
// file.
func TestBuildSessionInfoFromLiveStatusOnly(t *testing.T) {
	code := 7
	info := buildSessionInfo("live", session.Metadata{}, &protocol.Status{
		Name:          "live",
		Running:       true,
		Held:          true,
		PID:           4242,
		Rows:          24,
		Cols:          80,
		BytesRecorded: 1200,
		Command:       []string{"/bin/sh"},
		RecordPath:    "/srv/share/stream.rec",
		ExitCode:      &code,
	})

	if !info.Running || !info.Held {
		t.Fatalf("state lost: running=%v held=%v", info.Running, info.Held)
	}
	if info.PID != 4242 || info.Rows != 24 || info.Cols != 80 {
		t.Fatalf("geometry lost: %+v", info)
	}
	if len(info.Command) != 1 || info.Command[0] != "/bin/sh" {
		t.Fatalf("command lost: %v", info.Command)
	}
	if info.RecordPath != "/srv/share/stream.rec" {
		t.Fatalf("record path lost: %q", info.RecordPath)
	}
	if info.ExitCode == nil || *info.ExitCode != 7 {
		t.Fatalf("exit code lost: %v", info.ExitCode)
	}
	if text := sessionInfoText(info); text == "" {
		t.Fatal("empty text form")
	}
}
