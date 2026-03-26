package session

import (
	"testing"

	"github.com/esar/tools/go/ptyshare/internal/termstate"
)

func TestTerminalQueryResponderHandlesKnownVimStartupProbes(t *testing.T) {
	var r terminalQueryResponder
	forwarded, replies := r.Process([]byte("\x1b[>c\x1b]10;?\x07\x1b]11;?\x07"), func() termstate.Snapshot {
		return termstate.Snapshot{CursorRow: 1, CursorCol: 1}
	}, func() bool { return false })

	if len(forwarded) != 0 {
		t.Fatalf("forwarded len = %d, want 0", len(forwarded))
	}
	if len(replies) != 3 {
		t.Fatalf("replies len = %d, want 3", len(replies))
	}
	if string(replies[0]) != defaultDA2Response {
		t.Fatalf("DA2 reply = %q", string(replies[0]))
	}
	if string(replies[1]) != defaultForegroundReply {
		t.Fatalf("foreground reply = %q", string(replies[1]))
	}
	if string(replies[2]) != defaultBackgroundReply {
		t.Fatalf("background reply = %q", string(replies[2]))
	}
}

func TestTerminalQueryResponderCarriesPartialQueryAcrossChunks(t *testing.T) {
	var r terminalQueryResponder
	snapshot := func() termstate.Snapshot { return termstate.Snapshot{} }

	forwarded, replies := r.Process([]byte("\x1b]10"), snapshot, func() bool { return false })
	if len(forwarded) != 0 || len(replies) != 0 {
		t.Fatalf("unexpected output from partial query: forwarded=%q replies=%v", string(forwarded), replies)
	}

	forwarded, replies = r.Process([]byte(";?\x07"), snapshot, func() bool { return false })
	if len(forwarded) != 0 {
		t.Fatalf("forwarded = %q, want empty", string(forwarded))
	}
	if len(replies) != 1 || string(replies[0]) != defaultForegroundReply {
		t.Fatalf("replies = %#v, want carried OSC reply", replies)
	}
}

func TestTerminalQueryResponderPassesThroughUnknownCSIAndOSC(t *testing.T) {
	var r terminalQueryResponder
	snapshot := func() termstate.Snapshot { return termstate.Snapshot{} }

	forwarded, replies := r.Process([]byte("\x1b[2J\x1b]0;title\x07"), snapshot, func() bool { return false })
	if string(forwarded) != "\x1b[2J\x1b]0;title\x07" {
		t.Fatalf("forwarded = %q", string(forwarded))
	}
	if len(replies) != 0 {
		t.Fatalf("replies = %#v, want none", replies)
	}
}

func TestTerminalQueryResponderPreservesBusyboxViStartupTrace(t *testing.T) {
	var r terminalQueryResponder
	snapshot := func() termstate.Snapshot { return termstate.Snapshot{} }
	trace := "\x1b[?1049h\x1b[H\x1b[J\x1b[1;1Halpha\x1b[2;1Hbeta\x1b[3;1H~\x1b[24;1H\x1b[K- /tmp/vitrace.txt 1/2 50%\x1b[1;1H"

	forwarded, replies := r.Process([]byte(trace), snapshot, func() bool { return false })
	if string(forwarded) != trace {
		t.Fatalf("forwarded trace changed:\nwant %q\ngot  %q", trace, string(forwarded))
	}
	if len(replies) != 0 {
		t.Fatalf("replies = %#v, want none", replies)
	}
}

func TestTerminalQueryResponderRepliesToCursorQueryWhenAllowed(t *testing.T) {
	var r terminalQueryResponder
	snapshot := func() termstate.Snapshot {
		return termstate.Snapshot{CursorRow: 12, CursorCol: 34}
	}

	forwarded, replies := r.Process([]byte("\x1b[6n"), snapshot, func() bool { return true })
	if len(forwarded) != 0 {
		t.Fatalf("forwarded = %q, want empty", string(forwarded))
	}
	if len(replies) != 1 || string(replies[0]) != "\x1b[12;34R" {
		t.Fatalf("replies = %#v, want cursor position reply", replies)
	}
}

func TestTerminalQueryResponderLeavesCursorQueryVisibleWhenNotAllowed(t *testing.T) {
	var r terminalQueryResponder
	snapshot := func() termstate.Snapshot {
		return termstate.Snapshot{CursorRow: 12, CursorCol: 34}
	}

	forwarded, replies := r.Process([]byte("\x1b[6n"), snapshot, func() bool { return false })
	if string(forwarded) != "\x1b[6n" {
		t.Fatalf("forwarded = %q, want cursor query passthrough", string(forwarded))
	}
	if len(replies) != 0 {
		t.Fatalf("replies = %#v, want none", replies)
	}
}
