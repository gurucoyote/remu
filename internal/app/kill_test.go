package app

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/session"
)

// The group is the unit: a child that starts a background process must not leave
// it holding the PTY after kill.
func TestKillStopsTheWholeProcessGroup(t *testing.T) {
	deadSessionCache(t)
	name := "group-" + strings.ReplaceAll(t.Name(), "/", "-")
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- session.RunDaemon(session.Config{
			Name:     name,
			Command:  []string{"/bin/sh", "-c", "sleep 30 & wait"},
			NoPrompt: true,
		})
	}()
	if err := session.WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}
	t.Cleanup(func() { <-errCh })

	out, code := runRoot(t, "kill", name)
	if code != 0 {
		t.Fatalf("kill exit %d: %s", code, out)
	}
	if !strings.Contains(out, "stopped") {
		t.Fatalf("kill printed %q", out)
	}
	state, err := session.QueryStatus(paths, name)
	if err != nil {
		// A dead daemon answers through metadata; that counts as stopped too.
		meta, metaErr := session.ReadMetadata(paths.MetaPath)
		if metaErr != nil || meta.Running {
			t.Fatalf("session still running: query %v, metadata %v", err, metaErr)
		}
		return
	}
	if state.Running {
		t.Fatal("session still reports running after kill")
	}
}

// A process from the group must not survive: check the pid the shell prints.
func TestKillLeavesNoChildBehind(t *testing.T) {
	deadSessionCache(t)
	name := "group-child-" + strings.ReplaceAll(t.Name(), "/", "-")
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	pidFile := paths.SessionDir + "/child.pid"
	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- session.RunDaemon(session.Config{
			Name:     name,
			Command:  []string{"/bin/sh", "-c", "sleep 30 & echo $! > " + pidFile + "; wait"},
			NoPrompt: true,
		})
	}()
	if err := session.WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}
	t.Cleanup(func() { <-errCh })

	deadline := time.Now().Add(2 * time.Second)
	var pid int
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			if value, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil {
				pid = value
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("child never wrote its pid")
	}

	if _, code := runRoot(t, "kill", name); code != 0 {
		t.Fatalf("kill exit %d", code)
	}

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil {
			return // gone
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("child %d survived kill", pid)
}
