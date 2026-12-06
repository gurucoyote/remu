package session

import (
	"os"
	"testing"
	"time"
)

// In library mode the daemon runs in the caller's process, so stop must travel
// over the socket: signalling the daemon pid would kill the harness.
func TestStopSessionEndsAnInProcessDaemon(t *testing.T) {
	setTempCacheHome(t)
	name := uniqueTestSessionName("stop-rpc")
	paths, err := ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(Config{
			Name:     name,
			Command:  []string{"/bin/sh", "-c", "sleep 30"},
			NoPrompt: true,
			Rows:     24,
			Cols:     80,
			Record:   true,
		})
	}()
	if err := WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(paths.SessionDir) })

	if err := StopSession(paths, name, 3*time.Second); err != nil {
		t.Fatalf("StopSession: %v", err)
	}
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("RunDaemon returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not return after the stop request")
	}
	if _, err := os.Stat(paths.SocketPath); !os.IsNotExist(err) {
		t.Fatalf("socket still present (err %v)", err)
	}
	meta, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.Running {
		t.Fatal("metadata still claims the session runs")
	}
}
