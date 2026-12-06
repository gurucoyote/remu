package stream

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func i64(value int64) *int64 { return &value }

func writeEventsFile(t *testing.T, dir string, events []RecordEvent) string {
	t.Helper()
	path := filepath.Join(dir, "events.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create events: %v", err)
	}
	defer file.Close()
	for _, event := range events {
		if err := WriteEvent(file, event); err != nil {
			t.Fatalf("WriteEvent: %v", err)
		}
	}
	return path
}

// An offset event source must come back byte-identical to what the raw stream
// holds at that offset, otherwise the rebuilt screen is silently wrong.
func TestLoadOutputPayloadsReadsOffsets(t *testing.T) {
	dir := t.TempDir()
	recordPath := filepath.Join(dir, "stream.rec")
	if err := os.WriteFile(recordPath, []byte("hallo welt"), 0o600); err != nil {
		t.Fatalf("write record: %v", err)
	}
	eventsPath := writeEventsFile(t, dir, []RecordEvent{
		{Type: EventOutput, Timestamp: time.Now(), Offset: i64(0), Length: 5},
		{Type: EventOutput, Timestamp: time.Now(), Offset: i64(6), Length: 4},
	})

	events, err := ReadEventsWithOutput(eventsPath, recordPath)
	if err != nil {
		t.Fatalf("ReadEventsWithOutput: %v", err)
	}
	if got := string(events[0].Payload); got != "hallo" {
		t.Fatalf("first payload %q, want %q", got, "hallo")
	}
	if got := string(events[1].Payload); got != "welt" {
		t.Fatalf("second payload %q, want %q", got, "welt")
	}
}

// Recordings written before offsets existed keep their inline payload and must
// not need the raw stream at all.
func TestLoadOutputPayloadsKeepsInlinePayloads(t *testing.T) {
	dir := t.TempDir()
	eventsPath := writeEventsFile(t, dir, []RecordEvent{
		{Type: EventOutput, Timestamp: time.Now(), Payload: []byte("alt")},
	})

	events, err := ReadEventsWithOutput(eventsPath, filepath.Join(dir, "missing.rec"))
	if err != nil {
		t.Fatalf("ReadEventsWithOutput: %v", err)
	}
	if got := string(events[0].Payload); got != "alt" {
		t.Fatalf("payload %q, want %q", got, "alt")
	}
}

// An event pointing past the recording is a broken pair of files; saying so
// beats rendering a screen that silently lacks the tail.
func TestLoadOutputPayloadsRejectsOffsetsPastTheEnd(t *testing.T) {
	dir := t.TempDir()
	recordPath := filepath.Join(dir, "stream.rec")
	if err := os.WriteFile(recordPath, []byte("kurz"), 0o600); err != nil {
		t.Fatalf("write record: %v", err)
	}
	eventsPath := writeEventsFile(t, dir, []RecordEvent{
		{Type: EventOutput, Timestamp: time.Now(), Offset: i64(2), Length: 10},
	})

	_, err := ReadEventsWithOutput(eventsPath, recordPath)
	if err == nil {
		t.Fatal("expected an error for an offset past the end")
	}
	if !strings.Contains(err.Error(), "points past") {
		t.Fatalf("error %q does not explain the mismatch", err)
	}
}
