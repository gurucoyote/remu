package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A client that only has the socket, as a forwarding leaves it, must get status,
// screen and input from the daemon. Only the commands that need the session
// folder (kill, rm) go through the metadata on the host.
func TestIntegrationExplicitSocketServesWithoutMetadata(t *testing.T) {
	setTempCacheHome(t)

	name := uniqueTestSessionName("fwd")
	hostDir := tempDir(t)
	socketPath := filepath.Join(hostDir, "control.sock")

	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(Config{
			Name:       name,
			Command:    []string{"/bin/sh"},
			NoPrompt:   true,
			Rows:       10,
			Cols:       40,
			SocketPath: socketPath,
			Record:     true,
		})
	}()
	if err := WaitForControlSocket(socketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}

	// The client end: the socket arrives in its own directory, nothing else.
	clientDir := tempDir(t)
	remoteSocket := filepath.Join(clientDir, "remote.sock")
	if err := os.Symlink(socketPath, remoteSocket); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	paths, err := ResolvePathsWith(name, remoteSocket)
	if err != nil {
		t.Fatalf("ResolvePathsWith: %v", err)
	}
	if _, err := ReadMetadata(paths.MetaPath); err == nil {
		t.Fatal("test setup: client dir must not carry metadata")
	}

	state, err := QueryStatus(paths, name)
	if err != nil {
		t.Fatalf("QueryStatus over the forwarded socket: %v", err)
	}
	if !state.Running || state.Name != name {
		t.Fatalf("status %+v, want running session %q", state, name)
	}
	if state.RecordPath == "" || state.StartedAt.IsZero() {
		t.Fatalf("status does not carry the session facts: %+v", state)
	}

	if _, err := SendInput(paths, name, []byte("echo fwd-ok\n"), false); err != nil {
		t.Fatalf("SendInput: %v", err)
	}
	waitForScreenText(t, paths, name, "fwd-ok")

	screen, err := QueryScreen(paths, name)
	if err != nil {
		t.Fatalf("QueryScreen: %v", err)
	}
	if !strings.Contains(screen.Text, "fwd-ok") {
		t.Fatalf("screen lost the input: %q", screen.Text)
	}

	// The host side still owns the metadata and the pid.
	hostPaths, err := ResolvePathsWith(name, socketPath)
	if err != nil {
		t.Fatalf("ResolvePathsWith host: %v", err)
	}
	meta, err := ReadMetadata(hostPaths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata on the host: %v", err)
	}
	proc, err := os.FindProcess(meta.DaemonPID)
	if err != nil {
		t.Fatalf("FindProcess: %v", err)
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("SIGTERM: %v", err)
	}
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("RunDaemon: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not exit on SIGTERM")
	}
	if _, err := os.Stat(socketPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket still present: %v", err)
	}
}

func waitForScreenText(t *testing.T, paths Paths, name, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if screen, err := QueryScreen(paths, name); err == nil && strings.Contains(screen.Text, want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("screen never showed %q", want)
}
