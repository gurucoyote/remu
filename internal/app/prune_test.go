package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/session"
)

// runRootWithError runs a command and returns stdout, stderr and the exit code,
// so a test can assert what a human would read.
func runRootWithError(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	root := NewRootCmd()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err := root.Execute()
	errText := errOut.String()
	if errText == "" && err != nil {
		errText = err.Error()
	}
	return out.String(), errText, ExitCode(err)
}

// unusedPID is above the default pid_max on Linux, so no live process holds it.
const unusedPID = 1 << 22

func deadSessionCache(t *testing.T) string {
	t.Helper()
	// Short cache dir: the socket path has a 107-byte limit, and the shared
	// scratch path of the test runner is longer than that.
	dir, err := os.MkdirTemp("/tmp", "rmu-dead-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("REMU_SOCKET", "")
	session.SetSocketOverride("")
	return dir
}

func writeSessionMetadata(t *testing.T, name string, meta session.Metadata) session.Paths {
	t.Helper()
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths(%q): %v", name, err)
	}
	meta.Name = name
	if err := session.WriteMetadata(paths.MetaPath, meta); err != nil {
		t.Fatalf("WriteMetadata(%q): %v", name, err)
	}
	return paths
}

// A daemon that was killed leaves metadata claiming "running". status must say
// dead and exit like a missing session, not repeat the stale claim.
func TestStatusReportsADeadDaemon(t *testing.T) {
	deadSessionCache(t)
	writeSessionMetadata(t, "dead", session.Metadata{
		Running:   true,
		DaemonPID: unusedPID,
		Rows:      24,
		Cols:      80,
		StartedAt: time.Now().Add(-time.Hour),
	})

	out, code := runRoot(t, "status", "dead")
	if code != ExitCodeSessionMissing {
		t.Fatalf("status exit %d, want %d; output %q", code, ExitCodeSessionMissing, out)
	}
	if !strings.Contains(out, "dead") || !strings.Contains(out, "daemon gone") {
		t.Fatalf("status text %q does not report the dead daemon", out)
	}

	out, code = runRoot(t, "status", "dead", "--json")
	if code != ExitCodeSessionMissing {
		t.Fatalf("status --json exit %d, want %d; output %q", code, ExitCodeSessionMissing, out)
	}
	if !strings.Contains(out, `"daemon_gone": true`) {
		t.Fatalf("status --json %q lacks daemon_gone", out)
	}
}

func TestListMarksADeadDaemon(t *testing.T) {
	deadSessionCache(t)
	writeSessionMetadata(t, "dead", session.Metadata{Running: true, DaemonPID: unusedPID, Rows: 24, Cols: 80})

	out, code := runRoot(t, "list")
	if code != 0 {
		t.Fatalf("list exit %d: %q", code, out)
	}
	if !strings.Contains(out, "dead\tdead") {
		t.Fatalf("list output %q does not mark the session dead", out)
	}
}

func TestSendOnADeadDaemonNamesTheReason(t *testing.T) {
	deadSessionCache(t)
	writeSessionMetadata(t, "dead", session.Metadata{Running: true, DaemonPID: unusedPID, Rows: 24, Cols: 80})

	out, errText, code := runRootWithError(t, "send", "dead", "--text", "hallo")
	if code != ExitCodeSessionMissing {
		t.Fatalf("send exit %d, want %d; error %q output %q", code, ExitCodeSessionMissing, errText, out)
	}
	if !strings.Contains(errText, "daemon is gone") || !strings.Contains(errText, "remu rm dead") {
		t.Fatalf("send error %q neither names the dead daemon nor the cleanup command", errText)
	}
	if out != "" {
		t.Fatalf("send printed %q; the message belongs on stderr", out)
	}
}

func TestPruneRemovesOnlyDeadDaemons(t *testing.T) {
	deadSessionCache(t)
	deadPaths := writeSessionMetadata(t, "dead", session.Metadata{Running: true, DaemonPID: unusedPID, Rows: 24, Cols: 80})
	livePaths := writeSessionMetadata(t, "live", session.Metadata{Running: true, DaemonPID: os.Getpid(), Rows: 24, Cols: 80})

	out, code := runRoot(t, "prune", "--dry-run")
	if code != 0 {
		t.Fatalf("prune --dry-run exit %d: %q", code, out)
	}
	if !strings.Contains(out, "would remove dead") {
		t.Fatalf("dry run output %q does not name the dead session", out)
	}
	if _, err := os.Stat(deadPaths.SessionDir); err != nil {
		t.Fatalf("dry run removed the folder: %v", err)
	}

	out, code = runRoot(t, "prune")
	if code != 0 {
		t.Fatalf("prune exit %d: %q", code, out)
	}
	if !strings.Contains(out, "removed dead") {
		t.Fatalf("prune output %q does not report the removal", out)
	}
	if _, err := os.Stat(deadPaths.SessionDir); !os.IsNotExist(err) {
		t.Fatalf("dead session folder still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(livePaths.SessionDir, "session.json")); err != nil {
		t.Fatalf("live session was touched: %v", err)
	}
}

func TestPruneOlderSkipsRecentSessions(t *testing.T) {
	deadSessionCache(t)
	writeSessionMetadata(t, "fresh", session.Metadata{Running: true, DaemonPID: unusedPID, Rows: 24, Cols: 80, StartedAt: time.Now()})
	oldPaths := writeSessionMetadata(t, "old", session.Metadata{Running: false, DaemonPID: unusedPID, Rows: 24, Cols: 80, StartedAt: time.Now().Add(-72 * time.Hour)})

	out, code := runRoot(t, "prune", "--older", "24h")
	if code != 0 {
		t.Fatalf("prune --older exit %d: %q", code, out)
	}
	if strings.Contains(out, "removed fresh") {
		t.Fatalf("prune removed a recent session: %q", out)
	}
	if _, err := os.Stat(oldPaths.SessionDir); !os.IsNotExist(err) {
		t.Fatalf("old dead session survived: %v", err)
	}
}

func TestPruneSaysWhenThereIsNothingToDo(t *testing.T) {
	deadSessionCache(t)
	out, code := runRoot(t, "prune")
	if code != 0 || !strings.Contains(out, "nothing to prune") {
		t.Fatalf("prune on an empty cache: code %d, output %q", code, out)
	}
}

// Waiting on a dead daemon used to run into the timeout, which reads like a
// slow program. It has to fail at once and say why.
func TestWaitOnADeadDaemonFailsFast(t *testing.T) {
	deadSessionCache(t)
	writeSessionMetadata(t, "dead", session.Metadata{Running: true, DaemonPID: unusedPID, Rows: 24, Cols: 80})

	started := time.Now()
	out, errText, code := runRootWithError(t, "wait", "dead", "--text", "hallo", "--timeout", "30s")
	if code != ExitCodeSessionMissing {
		t.Fatalf("wait exit %d, want %d; error %q output %q", code, ExitCodeSessionMissing, errText, out)
	}
	if !strings.Contains(errText, "daemon is gone") {
		t.Fatalf("wait error %q does not name the dead daemon", errText)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("wait took %s; it must not poll a daemon that cannot answer", elapsed)
	}
}
