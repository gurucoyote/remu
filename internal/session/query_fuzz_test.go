package session

import (
	"bytes"
	"testing"
)

// The query filter sits between a child and its viewers: everything that is not
// a question must pass unchanged, every answer must be a real escape sequence,
// and running the filter over its own output must find nothing left to answer.
// A fuzz target catches the shapes the examples never try (split sequences,
// half escape sequences, binary junk).
func FuzzTerminalQueryFilter(f *testing.F) {
	seeds := [][]byte{
		[]byte("\x1b[6n"),
		[]byte("abc\x1b[6n"),
		[]byte("\x1b[c"),
		[]byte("\x1b[0c"),
		[]byte("\x1b[>c"),
		[]byte("\x1b[18t"),
		[]byte("\x1b[14t"),
		[]byte("\x1b[?2026$p"),
		[]byte("\x1b]10;?\x07"),
		[]byte("\x1b]11;?"),
		[]byte("\x1b]11;? split \x1b[6"),
		[]byte("plain text without escapes"),
		[]byte("\x1b"),
		[]byte("\x1b["),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		var responder terminalQueryResponder
		forwarded, replies := responder.Process(data)

		if !bytes.Contains(data, []byte{0x1b}) && !bytes.Equal(forwarded, data) {
			t.Fatalf("text without escapes must pass unchanged: input %q forwarded %q", data, forwarded)
		}
		if len(forwarded)+len(responder.pending) > len(data) {
			t.Fatalf("filter invented bytes: input %d, forwarded %d, pending %d",
				len(data), len(forwarded), len(responder.pending))
		}
		if len(replies) > bytes.Count(data, []byte{0x1b}) {
			t.Fatalf("%d replies for %d escape starts: %q", len(replies), bytes.Count(data, []byte{0x1b}), data)
		}
		for _, reply := range replies {
			if len(reply) < 2 || reply[0] != 0x1b {
				t.Fatalf("reply %q is not an escape sequence", reply)
			}
		}

		// The forwarded stream must be answer-free: a second pass finds nothing.
		var second terminalQueryResponder
		if _, again := second.Process(forwarded); len(again) != 0 {
			t.Fatalf("forwarded output still holds a query: input %q forwarded %q second %q", data, forwarded, again)
		}
	})
}
