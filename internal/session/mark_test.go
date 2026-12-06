package session

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/stream"
)

// TestInputMarkIsRecordedWithoutBytes: a marked write shows up in the status and
// in the event file, with who and how many bytes, but never with the bytes
// themselves - typed input can hold a password.
func TestInputMarkIsRecordedWithoutBytes(t *testing.T) {
	setTempCacheHome(t)
	td := startTestDaemon(t, uniqueTestSessionName("mark"), []string{"/bin/cat"}, true)
	defer td.stop(t)

	payload := []byte("geheim\n")
	if _, err := SendInputFrom(td.paths, td.name, payload, false, "agent"); err != nil {
		t.Fatalf("SendInputFrom: %v", err)
	}

	state := waitForStatus(t, td.paths, td.name, func(s protocol.Status) bool {
		return s.LastInputFrom == "agent" && s.LastInputAt != nil
	})
	if state.LastInputFrom != "agent" {
		t.Fatalf("status last input from %q, want agent", state.LastInputFrom)
	}

	events, err := stream.ReadEvents(td.paths.EventsPath)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	var found *stream.RecordEvent
	for i := range events {
		if events[i].Type == stream.EventInput {
			found = &events[i]
		}
	}
	if found == nil {
		t.Fatalf("no input event in %s", td.paths.EventsPath)
	}
	if found.From != "agent" {
		t.Fatalf("input event from %q, want agent", found.From)
	}
	if found.Bytes != len(payload) {
		t.Fatalf("input event bytes %d, want %d", found.Bytes, len(payload))
	}
	if len(found.Payload) != 0 {
		t.Fatalf("input event carries payload %q; it must not", found.Payload)
	}
	raw, err := os.ReadFile(td.paths.EventsPath)
	if err != nil {
		t.Fatalf("read event file: %v", err)
	}
	if bytes.Contains(raw, []byte("geheim")) {
		t.Fatalf("event file contains the typed text")
	}
	if !strings.Contains(string(raw), `"type":"input"`) {
		t.Fatalf("event file has no input line: %s", raw)
	}
}
