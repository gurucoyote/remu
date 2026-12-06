package session

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/termstate"
)

// A restarted session keeps its history, and the new events must point into the
// appended part of the recording, not back at offset zero of the old run.
func TestIntegrationRestartKeepsOffsetsConsistent(t *testing.T) {
	setTempCacheHome(t)
	name := uniqueTestSessionName("restart-int")

	paths := runToExit(t, name, []string{"/bin/sh", "-c", "printf 'erster lauf\\n'"})
	second := runToExit(t, name, []string{"/bin/sh", "-c", "printf 'zweiter lauf\\n'"})
	if second.SessionDir != paths.SessionDir {
		t.Fatalf("runs used different folders: %q vs %q", paths.SessionDir, second.SessionDir)
	}

	rec, err := os.ReadFile(second.RecordPath)
	if err != nil {
		t.Fatalf("read record: %v", err)
	}
	if !strings.Contains(string(rec), "zweiter lauf") {
		t.Fatalf("recording %q lacks the second run", rec)
	}
	if !strings.Contains(string(rec), "erster lauf") {
		t.Fatalf("restart dropped the earlier history: %q", rec)
	}

	// The screen of the stopped session must come from the current recording.
	snapshot, err := termstate.SnapshotFromEvents(second.RecordPath, second.EventsPath, 24, 80)
	if err != nil {
		t.Fatalf("SnapshotFromEvents: %v", err)
	}
	if !strings.Contains(snapshot.Text, "zweiter lauf") {
		t.Fatalf("rebuilt screen %q lacks the second run", snapshot.Text)
	}
}

// runToExit starts a daemon whose child ends at once and waits until the
// session reports that it stopped. Waiting for a socket would never succeed
// here, because a fast child may end before serve publishes it.
func runToExit(t *testing.T, name string, command []string) Paths {
	t.Helper()
	paths, err := ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(Config{Name: name, Command: command, NoPrompt: true, Record: true})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		meta, err := ReadMetadata(paths.MetaPath)
		if err == nil && !meta.Running {
			select {
			case <-errCh:
			case <-time.After(2 * time.Second):
				t.Fatalf("daemon did not exit after the child ended")
			}
			return paths
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("session never reported that it stopped")
	return Paths{}
}

// clear removes the recording; the events point into it, so they go as well.
func TestClearSessionRecordRemovesEvents(t *testing.T) {
	setTempCacheHome(t)
	name := uniqueTestSessionName("clear-int")
	// runToExit waits until the daemon has fully returned, so no writer can
	// overwrite the cleared metadata afterwards.
	paths := runToExit(t, name, []string{"/bin/sh", "-c", "printf 'spur\n'"})

	if _, err := os.Stat(paths.RecordPath); err != nil {
		t.Fatalf("recording missing before clear: %v", err)
	}
	if err := ClearSessionRecord(paths); err != nil {
		t.Fatalf("ClearSessionRecord: %v", err)
	}
	for _, path := range []string{paths.RecordPath, paths.EventsPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s still exists after clear (err %v)", path, err)
		}
	}
	meta, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.BytesRecorded != 0 {
		t.Fatalf("BytesRecorded %d after clear, want 0", meta.BytesRecorded)
	}
}
