package app

import (
	"testing"

	"github.com/esar/tools/go/ptyshare/internal/protocol"
)

func TestSnapshotLineDefaultsToCursorLine(t *testing.T) {
	snapshot := protocol.ScreenSnapshot{
		Text:      "first\nsecond\nthird",
		CursorRow: 2,
	}

	line, idx, err := snapshotLine(snapshot, 0)
	if err != nil {
		t.Fatalf("snapshotLine: %v", err)
	}
	if idx != 2 || line != "second" {
		t.Fatalf("got %d:%q, want 2:\"second\"", idx, line)
	}
}

func TestSnapshotWordUsesCursorColumn(t *testing.T) {
	snapshot := protocol.ScreenSnapshot{
		Text:      "alpha beta gamma",
		CursorRow: 1,
		CursorCol: 8,
	}

	word, err := snapshotWord(snapshot)
	if err != nil {
		t.Fatalf("snapshotWord: %v", err)
	}
	if word != "beta" {
		t.Fatalf("got %q, want beta", word)
	}
}

func TestSearchSnapshotFindsFirstMatchCaseInsensitive(t *testing.T) {
	snapshot := protocol.ScreenSnapshot{
		Text: "hello world\nsecond line",
	}

	match, err := searchSnapshot(snapshot, "WORLD", false)
	if err != nil {
		t.Fatalf("searchSnapshot: %v", err)
	}
	if match.Line != 1 || match.Column != 7 {
		t.Fatalf("got %d:%d, want 1:7", match.Line, match.Column)
	}
}
