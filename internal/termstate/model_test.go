package termstate

import (
	"fmt"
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

func TestModelSwitchesBuffersForAlternateScreen(t *testing.T) {
	model := New(24, 80)
	model.Feed([]byte("main prompt\n"))

	model.Feed([]byte("\x1b[?1049h\x1b[2J\x1b[Halt view"))
	alt := model.Snapshot()
	if !alt.Alternate {
		t.Fatal("expected alternate screen to be active")
	}
	if !strings.Contains(alt.Text, "alt view") {
		t.Fatalf("alternate snapshot %q missing alt content", alt.Text)
	}
	if strings.Contains(alt.Text, "main prompt") {
		t.Fatalf("alternate snapshot %q leaked primary buffer content", alt.Text)
	}

	model.Feed([]byte("\x1b[?1049l"))
	primary := model.Snapshot()
	if primary.Alternate {
		t.Fatal("expected alternate screen to be inactive")
	}
	if !strings.Contains(primary.Text, "main prompt") {
		t.Fatalf("primary snapshot %q missing restored primary content", primary.Text)
	}
	if strings.Contains(primary.Text, "alt view") {
		t.Fatalf("primary snapshot %q leaked alternate buffer content", primary.Text)
	}
}

func TestModelTracksCursorRedrawOperations(t *testing.T) {
	model := New(24, 80)
	model.Feed([]byte("first line\nsecond line"))
	model.Feed([]byte("\x1b[2;1H\x1b[2Kprompt> "))

	snapshot := model.Snapshot()
	if strings.Contains(snapshot.Text, "second line") {
		t.Fatalf("snapshot %q kept cleared line content", snapshot.Text)
	}
	if !strings.Contains(snapshot.Text, "prompt>") {
		t.Fatalf("snapshot %q missing rewritten line content", snapshot.Text)
	}
	if snapshot.CursorRow != 2 {
		t.Fatalf("unexpected cursor row after redraw: %d", snapshot.CursorRow)
	}
}

func TestModelDeletesCharactersAtCursor(t *testing.T) {
	model := New(24, 80)
	model.Feed([]byte("abcdef"))
	model.Feed([]byte("\x1b[1;3H\x1b[2P"))

	snapshot := model.Snapshot()
	if !strings.Contains(snapshot.Text, "abef") {
		t.Fatalf("snapshot %q missing deleted-char result", snapshot.Text)
	}
}

func TestModelDeletesLinesAtCursor(t *testing.T) {
	model := New(4, 20)
	model.Feed([]byte("one\ntwo\nthree"))
	model.Feed([]byte("\x1b[2;1H\x1b[1M"))

	snapshot := model.Snapshot()
	if strings.Contains(snapshot.Text, "two") {
		t.Fatalf("snapshot %q kept deleted line", snapshot.Text)
	}
	if !strings.Contains(snapshot.Text, "three") {
		t.Fatalf("snapshot %q missing shifted line", snapshot.Text)
	}
}

func TestModelTracksBusyboxViStartupTrace(t *testing.T) {
	model := New(24, 80)
	trace := "\x1b[?1049h\x1b[H\x1b[J\x1b[1;1Halpha\x1b[2;1Hbeta\x1b[3;1H~\x1b[4;1H~\x1b[5;1H~\x1b[6;1H~\x1b[7;1H~\x1b[8;1H~\x1b[9;1H~\x1b[10;1H~\x1b[11;1H~\x1b[12;1H~\x1b[13;1H~\x1b[14;1H~\x1b[15;1H~\x1b[16;1H~\x1b[17;1H~\x1b[18;1H~\x1b[19;1H~\x1b[20;1H~\x1b[21;1H~\x1b[22;1H~\x1b[23;1H~\x1b[1;1H\x1b[24;1H\x1b[K- /tmp/vitrace.txt 1/2 50%\x1b[1;1H"
	model.Feed([]byte(trace))

	snapshot := model.Snapshot()
	if !snapshot.Alternate {
		t.Fatal("expected alternate screen to be active")
	}
	if !strings.Contains(snapshot.Text, "alpha") {
		t.Fatalf("snapshot %q missing alpha", snapshot.Text)
	}
	if !strings.Contains(snapshot.Text, "beta") {
		t.Fatalf("snapshot %q missing beta", snapshot.Text)
	}
	if !strings.Contains(snapshot.Text, "- /tmp/vitrace.txt 1/2 50%") {
		t.Fatalf("snapshot %q missing status line", snapshot.Text)
	}
}

func TestHistoryKeepsLinesAboveTheScreen(t *testing.T) {
	model := NewWithHistory(5, 20, 100)
	var trace strings.Builder
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&trace, "line%02d\r\n", i)
	}
	model.Feed([]byte(trace.String()))

	snapshot := model.Snapshot()
	if !strings.Contains(snapshot.Text, "line09") {
		t.Fatalf("snapshot %q missing the top visible line", snapshot.Text)
	}
	if strings.Contains(snapshot.Text, "line08") {
		t.Fatalf("snapshot %q still holds a scrolled-off line", snapshot.Text)
	}
	if got := model.HistoryCount(); got != 8 {
		t.Fatalf("history count = %d, want 8", got)
	}
	all := model.History(100)
	if len(all) != 8 {
		t.Fatalf("history length = %d, want 8 (%q)", len(all), all)
	}
	if all[0] != "line01" || all[7] != "line08" {
		t.Fatalf("history = %q, want line01..line08", all)
	}
	if last := model.History(2); len(last) != 2 || last[0] != "line07" || last[1] != "line08" {
		t.Fatalf("last 2 = %q, want line07 and line08", last)
	}
	if none := model.History(0); none != nil {
		t.Fatalf("history(0) = %q, want nil", none)
	}
}

func TestHistoryWithoutStorageKeepsNothing(t *testing.T) {
	model := NewWithHistory(3, 20, 0)
	model.Feed([]byte("a\r\nb\r\nc\r\nd\r\ne\r\n"))
	if got := model.HistoryCount(); got != 0 {
		t.Fatalf("history count = %d, want 0", got)
	}
	if got := model.History(10); got != nil {
		t.Fatalf("history = %q, want nil", got)
	}
}

func TestHistoryRingDropsOldestLines(t *testing.T) {
	model := NewWithHistory(2, 20, 3)
	model.Feed([]byte("1\r\n2\r\n3\r\n4\r\n5\r\n6\r\n7\r\n"))
	if got := model.HistoryCount(); got != 3 {
		t.Fatalf("history count = %d, want 3", got)
	}
	want := []string{"4", "5", "6"}
	got := model.History(3)
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("history = %q, want %q", got, want)
	}
}
