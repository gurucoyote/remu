package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

func TestSessionInfoTextRunning(t *testing.T) {
	meta := session.Metadata{
		Name: "demo", Running: true, PID: 4242, Rows: 24, Cols: 80,
		BytesRecorded: 1520, StartedAt: time.Now(), Recording: true,
	}
	live := &protocol.Status{
		Name: "demo", Running: true, PID: 4242, Rows: 24, Cols: 80,
		ControllerClientID: "c1",
		Clients:            []protocol.ClientStatus{{ID: "c1"}, {ID: "c2"}},
		BytesRecorded:      1520,
		Recording:          true,
	}
	got := sessionInfoText(buildSessionInfo("demo", meta, live))
	want := "demo: running, pid 4242, 80x24, controller c1, 2 attached, recording, 1.5 KB"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if strings.ContainsAny(got, "{}[]") {
		t.Fatalf("text output contains JSON punctuation: %q", got)
	}
}

func TestSessionInfoTextStopped(t *testing.T) {
	exit := 7
	ended := time.Date(2026, 12, 5, 22, 0, 0, 0, time.UTC)
	meta := session.Metadata{
		Name: "alt", Running: false, PID: 0, Rows: 10, Cols: 40,
		BytesRecorded: 999, ExitCode: &exit, EndedAt: &ended,
	}
	got := sessionInfoText(buildSessionInfo("alt", meta, nil))
	want := "alt: stopped, pid 0, 40x10, exit code 7, ended 2026-12-05 22:00:00, not recording, 999 B kept"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSessionInfoTextHeld(t *testing.T) {
	exit := 0
	meta := session.Metadata{
		Name: "keep", Running: true, Held: true, PID: 99, Rows: 24, Cols: 80,
		BytesRecorded: 2048, ExitCode: &exit, Recording: true,
	}
	got := sessionInfoText(buildSessionInfo("keep", meta, nil))
	want := "keep: held, pid 99, 80x24, child exited with 0, recording, 2.0 KB"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSessionInfoJSONHasVersionAndFields(t *testing.T) {
	meta := session.Metadata{Name: "demo", Running: true, PID: 7, Rows: 24, Cols: 80}
	info := buildSessionInfo("demo", meta, nil)

	data, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, field := range []string{"version", "session", "running", "pid", "rows", "cols", "bytes_recorded", "started_at"} {
		if _, ok := decoded[field]; !ok {
			t.Fatalf("field %q missing from %s", field, data)
		}
	}
	if decoded["version"] != float64(1) {
		t.Fatalf("version %v, want 1", decoded["version"])
	}
}

func TestFormatBytes(t *testing.T) {
	cases := map[int64]string{
		0:          "0 B",
		999:        "999 B",
		1500:       "1.5 KB",
		2500000:    "2.5 MB",
		3000000000: "3.0 GB",
	}
	for in, want := range cases {
		if got := formatBytes(in); got != want {
			t.Fatalf("formatBytes(%d) = %q, want %q", in, got, want)
		}
	}
}
