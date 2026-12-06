package session

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
)

func TestIntegrationSendWritesWithoutTTY(t *testing.T) {
	setTempCacheHome(t)

	td := startTestDaemon(t, uniqueTestSessionName("send-sh-int"), []string{"/bin/sh"}, true)
	defer td.stop(t)

	payload := []byte("echo hallo\r")
	written, err := SendInput(td.paths, td.name, payload, false)
	if err != nil {
		t.Fatalf("SendInput: %v", err)
	}
	if written != len(payload) {
		t.Fatalf("SendInput wrote %d bytes, want %d", written, len(payload))
	}

	snapshot := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "hallo")
	})
	if !strings.Contains(snapshot.Text, "hallo") {
		t.Fatalf("expected hello output on screen, got %q", snapshot.Text)
	}

	// send must never take control of the session.
	state, err := QueryStatus(td.paths, td.name)
	if err != nil {
		t.Fatalf("QueryStatus: %v", err)
	}
	if state.ControllerClientID != "" {
		t.Fatalf("send took control: controller is %q", state.ControllerClientID)
	}
}

func TestIntegrationSendKeyClosesVim(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	filePath := filepath.Join(tempDir(t), "send-vim.txt")
	if err := os.WriteFile(filePath, []byte("alpha\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	td := startTestDaemon(t, uniqueTestSessionName("send-vim-int"), []string{"vim", "-Nu", "NONE", "-n", filePath}, true)

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Alternate && strings.Contains(snapshot.Text, "alpha")
	})

	// --text ":q!" plus Enter, as the CLI sends it.
	if _, err := SendInput(td.paths, td.name, []byte(":q!\r"), false); err != nil {
		t.Fatalf("SendInput vim quit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationSendRefusesAgainstController(t *testing.T) {
	setTempCacheHome(t)

	td := startTestDaemon(t, uniqueTestSessionName("send-conflict-int"), []string{"/bin/sh"}, true)
	defer td.stop(t)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.ControllerClientID == "c1"
	})

	_, err := SendInput(td.paths, td.name, []byte("echo blocked\r"), false)
	if !errors.Is(err, ErrControllerConflict) {
		t.Fatalf("expected ErrControllerConflict, got %v", err)
	}
	if got := ControllerConflictController(err); got != "c1" {
		t.Fatalf("conflict names controller %q, want c1", got)
	}

	if _, err := SendInput(td.paths, td.name, []byte("echo forced\r"), true); err != nil {
		t.Fatalf("SendInput force: %v", err)
	}
	snapshot := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "forced")
	})
	if strings.Contains(snapshot.Text, "blocked") {
		t.Fatalf("refused payload reached the session: %q", snapshot.Text)
	}

	state, err := QueryStatus(td.paths, td.name)
	if err != nil {
		t.Fatalf("QueryStatus: %v", err)
	}
	if state.ControllerClientID != "c1" {
		t.Fatalf("force changed control: controller is %q", state.ControllerClientID)
	}
}

func TestIntegrationSendToMissingSession(t *testing.T) {
	setTempCacheHome(t)

	name := uniqueTestSessionName("send-missing-int")
	paths, err := ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	_, err = SendInput(paths, name, []byte("x"), false)
	if !errors.Is(err, ErrSessionNotRunning) {
		t.Fatalf("expected ErrSessionNotRunning, got %v", err)
	}
}

// A child that ends while the daemon is still starting up must not leave the
// daemon blocked on a listener nobody closes.
func TestIntegrationDaemonExitsWhenChildEndsDuringStartup(t *testing.T) {
	setTempCacheHome(t)

	name := uniqueTestSessionName("early-exit-int")
	paths, err := ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	trueCmd, err := exec.LookPath("true")
	if err != nil {
		t.Skipf("no true command: %v", err)
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(Config{Name: name, Command: []string{trueCmd}, NoPrompt: true, Record: true})
	}()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("RunDaemon: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not exit after its child ended during startup")
	}

	if _, err := os.Stat(paths.SocketPath); err == nil {
		t.Fatalf("left a control socket behind: %s", paths.SocketPath)
	}
	meta, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.Running {
		t.Fatal("metadata still claims the session is running")
	}
}
