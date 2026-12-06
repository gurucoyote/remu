package session

import (
	"bytes"
	"testing"
)

func TestTerminalQueryResponderHandlesKnownVimStartupProbes(t *testing.T) {
	var r terminalQueryResponder
	forwarded, replies := r.Process([]byte("\x1b[>c\x1b]10;?\x07\x1b]11;?\x07"))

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

	forwarded, replies := r.Process([]byte("\x1b]10"))
	if len(forwarded) != 0 {
		t.Fatalf("unexpected output from partial query: forwarded=%q", string(forwarded))
	}
	if len(replies) != 0 {
		t.Fatalf("unexpected replies from partial query: %#v", replies)
	}

	forwarded, replies = r.Process([]byte(";?\x07"))
	if len(forwarded) != 0 {
		t.Fatalf("forwarded = %q, want empty", string(forwarded))
	}
	if len(replies) != 1 || string(replies[0]) != defaultForegroundReply {
		t.Fatalf("replies = %#v, want carried OSC reply", replies)
	}
}

func TestTerminalQueryResponderPassesThroughUnknownCSIAndOSC(t *testing.T) {
	var r terminalQueryResponder

	forwarded, replies := r.Process([]byte("\x1b[2J\x1b]0;title\x07"))
	if string(forwarded) != "\x1b[2J\x1b]0;title\x07" {
		t.Fatalf("forwarded = %q", string(forwarded))
	}
	if len(replies) != 0 {
		t.Fatalf("replies = %#v, want none", replies)
	}
}

func TestTerminalQueryResponderPreservesBusyboxViStartupTrace(t *testing.T) {
	var r terminalQueryResponder
	trace := "\x1b[?1049h\x1b[H\x1b[J\x1b[1;1Halpha\x1b[2;1Hbeta\x1b[3;1H~\x1b[24;1H\x1b[K- /tmp/vitrace.txt 1/2 50%\x1b[1;1H"

	forwarded, replies := r.Process([]byte(trace))
	if string(forwarded) != trace {
		t.Fatalf("forwarded trace changed:\nwant %q\ngot  %q", trace, string(forwarded))
	}
	if len(replies) != 0 {
		t.Fatalf("replies = %#v, want none", replies)
	}
}

// The cursor query is always taken out of the stream and never answered here:
// the rendered-screen model answers it, whether or not a client is attached.
func TestTerminalQueryResponderHidesCursorQueryAlways(t *testing.T) {
	var r terminalQueryResponder
	forwarded, replies := r.Process([]byte("\x1b[6n"))
	if len(forwarded) != 0 {
		t.Fatalf("forwarded = %q, want empty", string(forwarded))
	}
	if len(replies) != 0 {
		t.Fatalf("replies = %#v, want none; the model answers", replies)
	}
}

func TestTerminalQueryResponderHidesCursorQuerySplitAcrossChunks(t *testing.T) {
	var r terminalQueryResponder
	forwarded, replies := r.Process([]byte("text\x1b[6"))
	if string(forwarded) != "text" || len(replies) != 0 {
		t.Fatalf("first chunk forwarded=%q replies=%#v", string(forwarded), replies)
	}
	forwarded, replies = r.Process([]byte("nmehr"))
	if string(forwarded) != "mehr" || len(replies) != 0 {
		t.Fatalf("second chunk forwarded=%q replies=%#v", string(forwarded), replies)
	}
}

func TestTerminalQueryResponderAnswersDA1(t *testing.T) {
	var r terminalQueryResponder
	for _, query := range []string{"\x1b[c", "\x1b[0c"} {
		forwarded, replies := r.Process([]byte(query))
		if len(forwarded) != 0 {
			t.Fatalf("%q forwarded = %q, want empty", query, string(forwarded))
		}
		if len(replies) != 1 || string(replies[0]) != defaultDA1Response {
			t.Fatalf("%q replies = %#v, want %q", query, replies, defaultDA1Response)
		}
	}
}

// Size queries are swallowed here and answered by the screen model; the filter
// must not add a second answer.
func TestTerminalQueryResponderSwallowsWindowSizeQueries(t *testing.T) {
	var r terminalQueryResponder
	for _, query := range []string{"\x1b[18t", "\x1b[14t"} {
		forwarded, replies := r.Process([]byte(query))
		if len(forwarded) != 0 || len(replies) != 0 {
			t.Fatalf("%q: forwarded=%q replies=%#v, want both empty", query, string(forwarded), replies)
		}
	}
}

func TestTerminalQueryResponderAnswersModeReport(t *testing.T) {
	var r terminalQueryResponder
	forwarded, replies := r.Process([]byte("\x1b[?2026$p"))
	if len(forwarded) != 0 || len(replies) != 1 || string(replies[0]) != "\x1b[?2026;0$y" {
		t.Fatalf("forwarded=%q replies=%#v", string(forwarded), replies)
	}

	forwarded, replies = r.Process([]byte("\x1b[?ab$p"))
	if string(forwarded) != "\x1b[?ab$p" || len(replies) != 0 {
		t.Fatalf("non-numeric mode must pass through: forwarded=%q replies=%#v", string(forwarded), replies)
	}
}

// Regression from the fuzz target: a literal ESC followed by a query and text
// must not leave a query in the viewer stream (ESC + "[c" reads as DA1 again).
func TestTerminalQueryResponderDoesNotLeaveAQueryBehind(t *testing.T) {
	var r terminalQueryResponder
	forwarded, replies := r.Process([]byte("\x1b\x1b[c[c"))
	if len(replies) != 1 || string(replies[0]) != defaultDA1Response {
		t.Fatalf("replies = %#v, want one DA1 answer", replies)
	}
	if bytes.Contains(forwarded, []byte("\x1b[c")) {
		t.Fatalf("forwarded %q still holds a DA1 query", forwarded)
	}
	if string(forwarded) != "[c" {
		t.Fatalf("forwarded %q, want the remaining text %q", forwarded, "[c")
	}
}
