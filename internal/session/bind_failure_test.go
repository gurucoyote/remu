package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A socket that cannot be bound used to leave the daemon waiting in cleanup
// forever, because the child kept the PTY open. The call must return with the
// reason instead.
func TestRunDaemonReturnsWhenTheSocketCannotBeBound(t *testing.T) {
	longHome := filepath.Join(os.TempDir(), strings.Repeat("l", 120))
	if err := os.MkdirAll(longHome, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(longHome) })
	t.Setenv("XDG_CACHE_HOME", longHome)

	name := uniqueTestSessionName("bind")
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(Config{
			Name:     name,
			Command:  []string{"/bin/sh", "-c", "sleep 30"},
			NoPrompt: true,
		})
	}()

	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("RunDaemon returned nil although the socket path is too long")
		}
		if !strings.Contains(err.Error(), "socket") {
			t.Fatalf("error %q does not mention the socket", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunDaemon hung instead of reporting the bind failure")
	}
}
