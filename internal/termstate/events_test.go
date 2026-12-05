package termstate

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/stream"
)

func TestReconstructSegmentsKeepsGeometryPerStretch(t *testing.T) {
	long := strings.Repeat("A", 70)
	now := time.Now()
	events := []stream.RecordEvent{
		{Type: stream.EventResize, Timestamp: now, Rows: 10, Cols: 40},
		{Type: stream.EventOutput, Timestamp: now, Payload: []byte(long)},
		{Type: stream.EventResize, Timestamp: now.Add(time.Millisecond), Rows: 10, Cols: 100},
		{Type: stream.EventOutput, Timestamp: now.Add(2 * time.Millisecond), Payload: []byte("\r\n" + long)},
	}

	segments := ReconstructSegments(events, 24, 80)
	if len(segments) < 3 {
		t.Fatalf("expected a segment per resize plus the final one, got %d", len(segments))
	}

	at40 := segments[1]
	if at40.Cols != 40 {
		t.Fatalf("second segment cols %d, want 40", at40.Cols)
	}
	if !strings.Contains(at40.Snapshot.Text, strings.Repeat("A", 40)) {
		t.Fatalf("70 chars at 40 columns should wrap at 40, got %q", at40.Snapshot.Text)
	}
	if strings.Contains(at40.Snapshot.Text, long) {
		t.Fatalf("70 chars must not fit on one line at 40 columns")
	}

	final := segments[len(segments)-1]
	if final.Cols != 100 {
		t.Fatalf("final segment cols %d, want 100", final.Cols)
	}
	if !strings.Contains(final.Snapshot.Text, long) {
		t.Fatalf("70 chars still do not fit at 100 columns: %q", final.Snapshot.Text)
	}
}

func TestSnapshotFromEventsFallsBackToRecord(t *testing.T) {
	dir := t.TempDir()
	recordPath := dir + "/stream.rec"
	if err := os.WriteFile(recordPath, []byte("hello from the raw stream"), 0o600); err != nil {
		t.Fatalf("write record: %v", err)
	}

	snapshot, err := SnapshotFromEvents(recordPath, dir+"/missing-events.jsonl", 24, 80)
	if err != nil {
		t.Fatalf("SnapshotFromEvents: %v", err)
	}
	if !strings.Contains(snapshot.Text, "hello from the raw stream") {
		t.Fatalf("fallback did not read the record, got %q", snapshot.Text)
	}
}
