package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The log has to rotate while the daemon runs, so the daemon owns the file and
// swaps it. A write that crosses the bound renames the old file and continues
// in a new one; nothing is truncated, so the failure that caused a line is
// never lost.
func TestDaemonLogRotatesAtTheBound(t *testing.T) {
	path := filepath.Join(tempDir(t), "daemon.log")
	log, err := openDaemonLog(path, 100)
	if err != nil {
		t.Fatalf("openDaemonLog: %v", err)
	}
	t.Cleanup(func() { _ = log.Close() })

	first := strings.Repeat("a", 60) + "\n"
	if _, err := log.Write([]byte(first)); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Fatalf("rotated below the bound: stat %v", err)
	}

	second := strings.Repeat("b", 60) + "\n"
	if _, err := log.Write([]byte(second)); err != nil {
		t.Fatalf("second write: %v", err)
	}

	rotated, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatalf("read rotated log: %v", err)
	}
	if !strings.HasPrefix(string(rotated), first) {
		t.Fatalf("rotated log does not start with the first line: %q", rotated)
	}
	if !strings.Contains(string(rotated), "log rotated") {
		t.Fatalf("rotated log has no marker: %q", rotated)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read current log: %v", err)
	}
	if string(current) != second {
		t.Fatalf("current log %q, want only %q", current, second)
	}
}

// A second rotation replaces the previous daemon.log.1 instead of appending to
// it: two rotations must not turn into one file that grows forever.
func TestDaemonLogRotationReplacesOldFile(t *testing.T) {
	dir := tempDir(t)
	path := filepath.Join(dir, "daemon.log")
	if err := os.WriteFile(path+".1", []byte("old rotation\n"), 0o600); err != nil {
		t.Fatalf("seed old rotation: %v", err)
	}
	log, err := openDaemonLog(path, 10)
	if err != nil {
		t.Fatalf("openDaemonLog: %v", err)
	}
	t.Cleanup(func() { _ = log.Close() })

	if _, err := log.Write([]byte("0123456789abc\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	rotated, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatalf("read rotated log: %v", err)
	}
	if strings.Contains(string(rotated), "old rotation") {
		t.Fatalf("old rotation survived: %q", rotated)
	}
	if !strings.Contains(string(rotated), "log rotated") {
		t.Fatalf("rotated log has no marker: %q", rotated)
	}
}

// An unwritable session dir must not hide the session: the writer falls back to
// stderr and opening fails without a panic.
func TestDaemonLogFallsBackToStderr(t *testing.T) {
	if _, err := openDaemonLog(filepath.Join(tempDir(t), "missing", "daemon.log"), 10); err == nil {
		t.Fatal("openDaemonLog in a missing directory returned no error")
	}

	var rt runtime
	if got := rt.daemonLogWriter(); got != os.Stderr {
		t.Fatalf("writer %T, want os.Stderr", got)
	}
}

// Writing after Close fails instead of panicking; the callers ignore the error
// and the session keeps running.
func TestDaemonLogWriteAfterClose(t *testing.T) {
	path := filepath.Join(tempDir(t), "daemon.log")
	log, err := openDaemonLog(path, 100)
	if err != nil {
		t.Fatalf("openDaemonLog: %v", err)
	}
	if err := log.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := log.Write([]byte("late\n")); err == nil {
		t.Fatal("write after close returned no error")
	}
	if err := log.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}
