package app

import (
	"strings"
	"testing"

	"github.com/gurucoyote/remu/internal/protocol"
)

func TestFormatStyledScreen(t *testing.T) {
	screen := protocol.StyledScreen{
		Version:   1,
		Rows:      5,
		Cols:      40,
		CursorRow: 2,
		CursorCol: 3,
		Text:      "ok\nxxxxxx\n",
		Spans: []protocol.StyledSpan{
			{Row: 1, Col: 1, Text: "ok", Fg: "#00ff00"},
			{Row: 2, Col: 1, Text: "Fehler", Bold: true, Fg: "#ff0000"},
			{Row: 2, Col: 8, Text: " markiert", Reverse: true},
		},
	}

	got := formatStyledScreen(screen)
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected header plus two rows, got %d lines: %q", len(lines), got)
	}
	if !strings.HasPrefix(lines[0], "40x5, cursor row 2 column 3") {
		t.Fatalf("header %q", lines[0])
	}
	if lines[1] != "01: [fg=#00ff00]ok[/]" {
		t.Fatalf("row 1 %q", lines[1])
	}
	if lines[2] != "02: [bold, fg=#ff0000]Fehler[/] [reverse] markiert[/]" {
		t.Fatalf("row 2 %q", lines[2])
	}
}

func TestFormatStyledScreenKeepsCursorRowWhenEmpty(t *testing.T) {
	screen := protocol.StyledScreen{
		Version:   1,
		Rows:      4,
		Cols:      20,
		CursorRow: 3,
		CursorCol: 1,
	}
	got := formatStyledScreen(screen)
	if !strings.Contains(got, "03: (empty)") {
		t.Fatalf("cursor row missing from %q", got)
	}
}
