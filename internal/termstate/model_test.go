package termstate

import (
	"strings"
	"testing"
)

func TestModelTracksVisibleTextAndCursor(t *testing.T) {
	model := New(24, 80)
	model.Feed([]byte("hello\nprompt> "))

	snapshot := model.Snapshot()
	if !strings.Contains(snapshot.Text, "hello") {
		t.Fatalf("snapshot text %q missing hello", snapshot.Text)
	}
	if !strings.Contains(snapshot.Text, "prompt>") {
		t.Fatalf("snapshot text %q missing prompt", snapshot.Text)
	}
	if snapshot.CursorRow < 2 {
		t.Fatalf("unexpected cursor row: %d", snapshot.CursorRow)
	}
}

func TestModelTracksAlternateScreenMarkers(t *testing.T) {
	model := New(24, 80)
	model.Feed([]byte("\x1b[?1049h"))
	if !model.Snapshot().Alternate {
		t.Fatal("expected alternate screen to be enabled")
	}

	model.Feed([]byte("\x1b[?1049l"))
	if model.Snapshot().Alternate {
		t.Fatal("expected alternate screen to be disabled")
	}
}
