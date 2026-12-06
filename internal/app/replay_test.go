package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/session"
	"github.com/gurucoyote/remu/internal/stream"
)

// writeReplayFixture builds a session folder the way the daemon leaves it: a
// raw stream, an event file and metadata.
func writeReplayFixture(t *testing.T, name, raw string, events []stream.RecordEvent) session.Paths {
	t.Helper()
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	if err := os.MkdirAll(paths.SessionDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(paths.RecordPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write record: %v", err)
	}
	file, err := stream.OpenEventFile(paths.EventsPath)
	if err != nil {
		t.Fatalf("OpenEventFile: %v", err)
	}
	for _, event := range events {
		if err := stream.WriteEvent(file, event); err != nil {
			t.Fatalf("WriteEvent: %v", err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close events: %v", err)
	}
	// --steps rebuilds frames from the events at the recorded geometry, so the
	// metadata has to be there.
	if err := session.WriteMetadata(paths.MetaPath, session.Metadata{
		Name: name, Rows: 10, Cols: 40, RecordPath: paths.RecordPath,
	}); err != nil {
		t.Fatalf("WriteMetadata: %v", err)
	}
	return paths
}

func replayEvents(base time.Time, outputs ...string) []stream.RecordEvent {
	events := []stream.RecordEvent{{Type: stream.EventResize, Timestamp: base, Rows: 10, Cols: 40}}
	for i, out := range outputs {
		events = append(events, stream.RecordEvent{
			Type:      stream.EventOutput,
			Timestamp: base.Add(time.Duration(i) * 20 * time.Millisecond),
			Payload:   []byte(out),
		})
	}
	return events
}

// Raw replay is the measurement path: the bytes must come out unchanged.
func TestReplayRawWritesTheRecordUnchanged(t *testing.T) {
	deadSessionCache(t)
	raw := "eins\r\nzwei\r\n\x1b[31mfarbig\x1b[0m\r\n"
	writeReplayFixture(t, "raw", raw, replayEvents(time.Now(), raw))

	out, code := runRoot(t, "replay", "raw")
	if code != 0 {
		t.Fatalf("replay exit %d", code)
	}
	if out != raw {
		t.Fatalf("replay wrote %q, want %q", out, raw)
	}
}

// --timing replays the recorded chunks in order; the bytes are the claim, the
// gaps are decoration and are not measured here.
func TestReplayTimingWritesTheRecordedChunksInOrder(t *testing.T) {
	deadSessionCache(t)
	writeReplayFixture(t, "timed", "aa bb", replayEvents(time.Now(), "aa", " ", "bb"))

	out, code := runRoot(t, "replay", "timed", "--timing")
	if code != 0 {
		t.Fatalf("replay --timing exit %d", code)
	}
	if out != "aa bb" {
		t.Fatalf("replay --timing wrote %q, want %q", out, "aa bb")
	}
}

// --steps is what a human reads after a resize went wrong: one frame per
// geometry, each stating the size it was drawn at.
func TestReplayStepsPrintsOneFramePerGeometry(t *testing.T) {
	deadSessionCache(t)
	base := time.Now()
	events := []stream.RecordEvent{
		{Type: stream.EventResize, Timestamp: base, Rows: 10, Cols: 40},
		{Type: stream.EventOutput, Timestamp: base.Add(time.Millisecond), Payload: []byte("vorher")},
		{Type: stream.EventResize, Timestamp: base.Add(2 * time.Millisecond), Rows: 10, Cols: 20},
		{Type: stream.EventOutput, Timestamp: base.Add(3 * time.Millisecond), Payload: []byte("nachher")},
	}
	writeReplayFixture(t, "steps", "vorhernachher", events)

	out, code := runRoot(t, "replay", "steps", "--steps")
	if code != 0 {
		t.Fatalf("replay --steps exit %d", code)
	}
	for _, want := range []string{"--- frame 40x10", "--- frame 20x10", "vorher", "nachher"} {
		if !strings.Contains(out, want) {
			t.Fatalf("steps output %q lacks %q", out, want)
		}
	}
}

// New recordings store output as offset and length. Replay must read both
// shapes, because old sessions stay on disk forever.
func TestReplayReadsOffsetEvents(t *testing.T) {
	deadSessionCache(t)
	raw := "alt und neu"
	offset := func(n int64) *int64 { return &n }
	base := time.Now()
	events := []stream.RecordEvent{
		{Type: stream.EventResize, Timestamp: base, Rows: 10, Cols: 40},
		{Type: stream.EventOutput, Timestamp: base.Add(time.Millisecond), Offset: offset(0), Length: 8},
		{Type: stream.EventOutput, Timestamp: base.Add(2 * time.Millisecond), Offset: offset(8), Length: 3},
	}
	writeReplayFixture(t, "offsets", raw, events)

	out, code := runRoot(t, "replay", "offsets", "--timing")
	if code != 0 {
		t.Fatalf("replay --timing exit %d", code)
	}
	if out != raw {
		t.Fatalf("replay wrote %q, want %q", out, raw)
	}

	steps, code := runRoot(t, "replay", "offsets", "--steps")
	if code != 0 {
		t.Fatalf("replay --steps exit %d", code)
	}
	if !strings.Contains(steps, "alt und neu") {
		t.Fatalf("steps output %q lacks the rebuilt text", steps)
	}
}
