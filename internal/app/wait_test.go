package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/session"
)

// shortCacheRoot keeps the socket paths under the Unix limit; the daemon
// builds <root>/remu/sessions/<name>/control.sock.
func shortCacheRoot() string {
	const maxRootLen = 24
	if len(os.TempDir()) <= maxRootLen {
		return os.TempDir()
	}
	if info, err := os.Stat("/tmp"); err == nil && info.IsDir() {
		return "/tmp"
	}
	return os.TempDir()
}

func setTempCacheHome(t *testing.T) {
	t.Helper()
	base, err := os.MkdirTemp(shortCacheRoot(), "rwait-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	t.Setenv("XDG_CACHE_HOME", filepath.Join(base, "cache"))
}

func uniqueWaitSessionName(prefix string) string {
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixNano()%1e6, os.Getpid())
}

// startWaitDaemon runs a daemon in-process and returns its paths plus a
// function that stops it again.
func startWaitDaemon(t *testing.T, command []string) (session.Paths, string) {
	t.Helper()

	name := uniqueWaitSessionName("wait-int")
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- session.RunDaemon(session.Config{
			Name:     name,
			Command:  command,
			NoPrompt: true,
		})
	}()

	t.Cleanup(func() {
		if meta, err := session.ReadMetadata(paths.MetaPath); err == nil && meta.PID > 0 {
			if proc, err := os.FindProcess(meta.PID); err == nil {
				_ = proc.Signal(syscall.SIGKILL)
			}
		}
		select {
		case <-errCh:
		case <-time.After(3 * time.Second):
		}
	})

	// A child may exit before the socket ever appears; then the test works
	// from the metadata, which is exactly what wait does for a stopped session.
	deadline := startedAt.Add(3 * time.Second)
	for {
		if _, err := session.QueryStatus(paths, name); err == nil {
			break
		}
		if meta, err := session.ReadMetadata(paths.MetaPath); err == nil && !meta.Running {
			break
		}
		select {
		case err := <-errCh:
			t.Fatalf("daemon exited before the session was usable: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %q did not become ready", name)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return paths, name
}

func TestWaitForTextReturnsBeforeTimeout(t *testing.T) {
	setTempCacheHome(t)

	paths, name := startWaitDaemon(t, []string{"/bin/sh", "-c", "sleep 1; echo fertig; sleep 10"})

	start := time.Now()
	result, err := waitForCondition(paths, name, waitCondition{kind: "text", text: "fertig"}, 10*time.Second, 25*time.Millisecond)
	if err != nil {
		t.Fatalf("waitForCondition: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed > 5*time.Second {
		t.Fatalf("wait returned after %s, expected well before the 10s timeout", elapsed)
	}
	if result.Line < 1 || result.Column < 1 {
		t.Fatalf("missing match position: %+v", result)
	}
	if result.At.IsZero() {
		t.Fatal("missing timestamp")
	}
}

func TestWaitExitReturnsChildCode(t *testing.T) {
	setTempCacheHome(t)

	paths, name := startWaitDaemon(t, []string{"/bin/sh", "-c", "sleep 200ms; exit 7"})

	result, err := waitForCondition(paths, name, waitCondition{kind: "exit"}, 10*time.Second, 25*time.Millisecond)
	if err != nil {
		t.Fatalf("waitForCondition: %v", err)
	}
	if result.ExitCode == nil || *result.ExitCode != 7 {
		t.Fatalf("exit code %v, want 7", result.ExitCode)
	}
}

func TestWaitIdle(t *testing.T) {
	setTempCacheHome(t)

	paths, name := startWaitDaemon(t, []string{"/bin/sh", "-c", "printf x; sleep 10"})

	result, err := waitForCondition(paths, name, waitCondition{kind: "idle", idle: 300 * time.Millisecond}, 10*time.Second, 25*time.Millisecond)
	if err != nil {
		t.Fatalf("waitForCondition: %v", err)
	}
	if result.IdleMS < 300 {
		t.Fatalf("idle_ms %d, want >= 300", result.IdleMS)
	}
}

func TestWaitTimesOut(t *testing.T) {
	setTempCacheHome(t)

	paths, name := startWaitDaemon(t, []string{"/bin/sh", "-c", "sleep 10"})

	_, err := waitForCondition(paths, name, waitCondition{kind: "text", text: "nie"}, 300*time.Millisecond, 25*time.Millisecond)
	if !errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("expected ErrWaitTimeout, got %v", err)
	}
	if code := ExitCode(err); code != ExitCodeTimeout {
		t.Fatalf("exit code %d, want %d", code, ExitCodeTimeout)
	}
}

func TestWaitOnMissingSession(t *testing.T) {
	setTempCacheHome(t)

	name := uniqueWaitSessionName("wait-missing")
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	_, err = waitForCondition(paths, name, waitCondition{kind: "exit"}, time.Second, 25*time.Millisecond)
	if !errors.Is(err, session.ErrSessionNotRunning) {
		t.Fatalf("expected ErrSessionNotRunning, got %v", err)
	}
	if code := ExitCode(err); code != ExitCodeSessionMissing {
		t.Fatalf("exit code %d, want %d", code, ExitCodeSessionMissing)
	}
}

func TestWaitRejectsMultipleConditions(t *testing.T) {
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"wait", "x", "--text", "a", "--exit"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected an error")
	}
	if code := ExitCode(err); code != ExitCodeUsage {
		t.Fatalf("exit code %d, want %d", code, ExitCodeUsage)
	}
}

// A capped recording must not look like silence: the child keeps writing, so
// wait --idle has to keep waiting until the output really stops.
func TestWaitIdleCountsOutputNotRecordedBytes(t *testing.T) {
	dir := shortCacheRoot()
	t.Setenv("XDG_CACHE_HOME", dir)

	name := "idleprobe"
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- session.RunDaemon(session.Config{
			Name:     name,
			Command:  []string{"/bin/sh", "-c", "while true; do echo ticktock; sleep 0.1; done"},
			NoPrompt: true,
			// Small on purpose: the recording stops early, the output does not.
			RecordMaxBytes: 1024,
			Record:         true,
		})
	}()
	if err := session.WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}
	t.Cleanup(func() {
		_, _ = session.SendInput(paths, name, []byte{0x03}, true)
		select {
		case <-errCh:
		case <-time.After(3 * time.Second):
		}
	})

	_, errText, code := runRootWithError(t, "wait", name, "--idle", "1s", "--timeout", "2500ms")
	if code != ExitCodeTimeout {
		t.Fatalf("wait --idle while output continues: code %d, want %d; error %q", code, ExitCodeTimeout, errText)
	}
	if !strings.Contains(errText, "idle") {
		t.Fatalf("error %q does not mention idle", errText)
	}
}
