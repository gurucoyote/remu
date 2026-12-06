package termstate

import "testing"

// A styled repaint has to survive a round trip: text, cursor, screen mode and
// every span attribute the sidecar reports.
func TestRepaintStyledForTerminalRoundTrip(t *testing.T) {
	stream := "\x1b[2J\x1b[H" +
		"\x1b[31mrot\x1b[0m plain\r\n" +
		"\x1b[1;44mwei\x1b[0m " +
		"\x1b[3;4;38;5;33mkursivblau\x1b[0m " +
		"\x1b[7;9mreverse\x1b[0m\r\n" +
		"\x1b[2mdim\x1b[0m"

	src := New(10, 80)
	src.Feed([]byte(stream))
	before := src.Styled()

	dst := New(before.Rows, before.Cols)
	dst.Feed(RepaintStyledForTerminal(before))
	after := dst.Styled()

	if after.Text != before.Text {
		t.Fatalf("text differs:\nbefore %q\nafter  %q", before.Text, after.Text)
	}
	if after.Alternate != before.Alternate {
		t.Fatalf("alternate %v, want %v", after.Alternate, before.Alternate)
	}
	if len(before.Spans) == 0 {
		t.Fatal("source has no spans; the test proves nothing")
	}
	if len(after.Spans) != len(before.Spans) {
		t.Fatalf("span count %d, want %d:\nbefore %+v\nafter %+v", len(after.Spans), len(before.Spans), before.Spans, after.Spans)
	}
	for i := range before.Spans {
		want, got := before.Spans[i], after.Spans[i]
		if want.Row != got.Row || want.Col != got.Col || want.Text != got.Text {
			t.Fatalf("span %d position/text: before %+v after %+v", i, want, got)
		}
		if want.Fg != got.Fg {
			t.Errorf("span %d (%q) fg %q, want %q", i, want.Text, got.Fg, want.Fg)
		}
		if want.Bg != got.Bg {
			t.Errorf("span %d (%q) bg %q, want %q", i, want.Text, got.Bg, want.Bg)
		}
		if want.Bold != got.Bold || want.Dim != got.Dim || want.Italic != got.Italic ||
			want.Reverse != got.Reverse || want.Strikethrough != got.Strikethrough ||
			(want.Underline != "") != (got.Underline != "") {
			t.Errorf("span %d (%q) attributes differ: before %+v after %+v", i, want.Text, want, got)
		}
	}
}
