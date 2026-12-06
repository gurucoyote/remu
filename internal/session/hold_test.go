package session

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
)

func TestIntegrationHoldKeepsSessionAfterChildExit(t *testing.T) {
	setTempCacheHome(t)

	name := uniqueTestSessionName("hold")
	paths, err := ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(Config{
			Name:     name,
			Command:  []string{"/bin/sh", "-c", "printf 'ende-hold\\n'; exit 7"},
			NoPrompt: true,
			Rows:     10,
			Cols:     40,
			Hold:     true,
			Record:   true,
		})
	}()
	if err := WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}

	state := waitForHeld(t, paths, name)
	if !state.Running {
		t.Fatal("held session reports running=false; the daemon must stay up")
	}
	if state.ExitCode == nil || *state.ExitCode != 7 {
		t.Fatalf("exit code %v, want 7", state.ExitCode)
	}

	// The daemon must not have exited.
	select {
	case err := <-errCh:
		t.Fatalf("daemon exited while holding: %v", err)
	default:
	}

	// The last screen stays readable through the socket.
	screen, err := QueryScreen(paths, name)
	if err != nil {
		t.Fatalf("QueryScreen: %v", err)
	}
	if !strings.Contains(screen.Text, "ende-hold") {
		t.Fatalf("held screen lost its text: %q", screen.Text)
	}

	// Attaching works, control is refused with a message, detach still works.
	client := attachTestClient(t, paths, name, "c1", true, true)
	if err := client.sendInput("x"); err != nil {
		t.Fatalf("send input over attach conn: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	client.close()

	// Non-interactive send is refused, and the reason names the exit code.
	if _, err := SendInput(paths, name, []byte("x"), true); err == nil {
		t.Fatal("send to a held session succeeded")
	} else if !strings.Contains(err.Error(), "held") {
		t.Fatalf("send error does not explain the hold: %v", err)
	}

	// Metadata carries the hold for readers without a daemon.
	meta, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if !meta.Held || meta.ExitCode == nil || *meta.ExitCode != 7 {
		t.Fatalf("metadata does not record the hold: %+v", meta)
	}

	// kill sends SIGTERM to the daemon (the child is gone): socket, metadata
	// and process end.
	if meta.DaemonPID == 0 {
		t.Fatal("metadata carries no daemon pid")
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
		t.Fatal("held daemon did not exit on SIGTERM")
	}

	if _, err := os.Stat(paths.SocketPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket still present after shutdown: %v", err)
	}
	meta, err = ReadMetadata(paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata after shutdown: %v", err)
	}
	if meta.Running {
		t.Fatal("metadata still says running after shutdown")
	}
}

func TestIntegrationWithoutHoldDaemonExitsWithChild(t *testing.T) {
	setTempCacheHome(t)

	name := uniqueTestSessionName("nohold")
	paths, err := ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(Config{
			Name:     name,
			Command:  []string{"/bin/sh", "-c", "printf 'kurz\\n'"},
			NoPrompt: true,
			Rows:     10,
			Cols:     40,
			Record:   true,
		})
	}()

	// No socket wait: the child can end before the socket is published, which is
	// exactly the case that must end the daemon instead of holding it.
	waitForDaemonExit(t, errCh)

	meta, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.Held {
		t.Fatal("session without --hold must not be marked held")
	}
	if meta.Running {
		t.Fatal("session without --hold must be stopped after the child exits")
	}
}

func waitForHeld(t *testing.T, paths Paths, name string) protocol.Status {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state, err := QueryStatus(paths, name)
		if err == nil && state.Held {
			return state
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("session never reported held")
	return protocol.Status{}
}
