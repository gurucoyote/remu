package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionRunningMarksStaleMetadataStopped(t *testing.T) {
	t.Helper()

	base := t.TempDir()
	paths := Paths{
		SessionDir: filepath.Join(base, "stale"),
		SocketPath: filepath.Join(base, "stale", "control.sock"),
		MetaPath:   filepath.Join(base, "stale", "meta.json"),
		RecordPath: filepath.Join(base, "stale", "stream.rec"),
	}

	started := time.Now().Add(-time.Minute)
	meta := Metadata{
		Name:       "stale",
		PID:        os.Getpid(),
		Running:    true,
		SocketPath: paths.SocketPath,
		RecordPath: paths.RecordPath,
		StartedAt:  started,
	}
	if err := WriteMetadata(paths.MetaPath, meta); err != nil {
		t.Fatalf("write metadata: %v", err)
	}

	running, err := SessionRunning(paths, "stale")
	if err != nil {
		t.Fatalf("session running: %v", err)
	}
	if running {
		t.Fatal("running = true, want false for stale session metadata")
	}

	updated, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		t.Fatalf("read updated metadata: %v", err)
	}
	if updated.Running {
		t.Fatal("metadata running = true after stale-session refresh")
	}
	if updated.EndedAt == nil {
		t.Fatal("metadata ended_at was not populated for stale session")
	}
}
