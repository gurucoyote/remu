package termstate

import (
	"strings"
	"testing"
)

// A repaint has to carry everything a viewer needs: text, cursor and the screen
// mode. The alternate screen is the one that used to go missing.
func TestRepaintForTerminalRoundTrip(t *testing.T) {
	cases := []struct {
		name   string
		stream string
	}{
		{"vim", "\x1b[?1049h\x1b[2J\x1b[Halpha\x1b[2;1Hbeta\x1b[3;1H~\x1b[10;1H\x1b[K- notes.txt 1/2 50%\x1b[1;3H"},
		{"shell", "hallo\r\nwelt\r\n$ ls"},
		{"long line", "\x1b[H" + strings.Repeat("x", 100) + "\x1b[2;1Hzweite"},
	}

	for _, tc := range cases {
		src := New(10, 80)
		src.Feed([]byte(tc.stream))
		before := src.Snapshot()

		dst := New(before.Rows, before.Cols)
		dst.Feed(RepaintForTerminal(before))
		after := dst.Snapshot()

		if after.Alternate != before.Alternate {
			t.Errorf("%s: alternate %v, want %v", tc.name, after.Alternate, before.Alternate)
		}
		if after.Text != before.Text {
			t.Errorf("%s: text differs after repaint:\nbefore %q\nafter  %q", tc.name, before.Text, after.Text)
		}
		if after.CursorRow != before.CursorRow || after.CursorCol != before.CursorCol {
			t.Errorf("%s: cursor %d,%d, want %d,%d", tc.name,
				after.CursorRow, after.CursorCol, before.CursorRow, before.CursorCol)
		}
	}
}
