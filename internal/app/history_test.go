package app

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/gurucoyote/remu/internal/session"
)

// startHistorySessionForAppTest starts a session whose screen model keeps a
// known number of scrolled-off lines, so the reading path can be checked
// against output that really left the screen.
func startHistorySessionForAppTest(t *testing.T, name string, rows, cols, historyLines int) {
	t.Helper()
	startSessionConfigForAppTest(t, session.Config{
		Name:         name,
		Command:      []string{"/bin/sh"},
		NoPrompt:     true,
		Rows:         rows,
		Cols:         cols,
		HistoryLines: historyLines,
	})
}

func screenLines(out string) []string {
	return strings.Split(strings.TrimRight(out, "\n"), "\n")
}

func hasLine(lines []string, want string) bool {
	return indexOfLine(lines, want) >= 0
}

func indexOfLine(lines []string, want string) int {
	for i, line := range lines {
		if strings.TrimRight(line, " ") == want {
			return i
		}
	}
	return -1
}

// TestScreenHistoryReachesScrolledOffLines is the point of the history: an
// agent that reads the pane after more output than fits must still see the
// beginning, which plain `screen` cannot show.
func TestScreenHistoryReachesScrolledOffLines(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rmu-hist-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("REMU_HISTORY", "")

	name := "histprobe"
	startHistorySessionForAppTest(t, name, 5, 40, 20)

	if _, code := runRoot(t, "send", name, "--text", "seq 1 12", "--as", "agent"); code != 0 {
		t.Fatalf("send: code %d", code)
	}
	if _, code := runRoot(t, "wait", name, "--text", "12", "--timeout", "5s"); code != 0 {
		t.Fatalf("wait: code %d", code)
	}

	plain, code := runRoot(t, "screen", name)
	if code != 0 {
		t.Fatalf("screen: code %d", code)
	}
	if hasLine(screenLines(plain), "1") {
		t.Fatalf("plain screen %q still holds the first line; the test needs it scrolled off", plain)
	}

	out, code := runRoot(t, "screen", name, "--history", "20")
	if code != 0 {
		t.Fatalf("screen --history: code %d", code)
	}
	lines := screenLines(out)
	if len(lines) < 10 {
		t.Fatalf("screen --history returned %d lines, want history plus screen: %q", len(lines), out)
	}
	if !hasLine(lines, "1") || !hasLine(lines, "12") {
		t.Fatalf("screen --history %q does not reach from the first to the last line", out)
	}
	if indexOfLine(lines, "1") > indexOfLine(lines, "12") {
		t.Fatalf("screen --history %q puts line 1 after line 12", out)
	}

	// --from-line starts at a retained line instead of the retained start, so a
	// reader can page through. The absolute line is the one --from-line 1 shows.
	full, code := runRoot(t, "screen", name, "--from-line", "1")
	if code != 0 {
		t.Fatalf("screen --from-line 1: code %d", code)
	}
	fullLines := screenLines(full)
	fifth := indexOfLine(fullLines, "5")
	if fifth < 0 {
		t.Fatalf("--from-line 1 output %q does not contain line 5", full)
	}
	tail, code := runRoot(t, "screen", name, "--from-line", strconv.Itoa(fifth+1))
	if code != 0 {
		t.Fatalf("screen --from-line: code %d", code)
	}
	if got := strings.TrimRight(screenLines(tail)[0], " "); got != "5" {
		t.Fatalf("--from-line %d starts at %q, want 5", fifth+1, got)
	}

	// The tmux spelling of the same read.
	cap, code := runRoot(t, "tmux", "capture-pane", "-t", name, "-p", "-S", "-20")
	if code != 0 {
		t.Fatalf("capture-pane -S: code %d", code)
	}
	if !hasLine(screenLines(cap), "1") || !hasLine(screenLines(cap), "12") {
		t.Fatalf("capture-pane -S -20 = %q, want first and last line", cap)
	}
	all, code := runRoot(t, "tmux", "capture-pane", "-t", name, "-S", "-")
	if code != 0 || !hasLine(screenLines(all), "1") {
		t.Fatalf("capture-pane -S -: code %d output %q", code, all)
	}
}

// REMU_HISTORY=0 is the documented way to keep nothing, and it must be
// honoured by the session, not overridden by a default on the way.
func TestHistoryCanBeSwitchedOff(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rmu-histoff-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)

	name := "nohist"
	startHistorySessionForAppTest(t, name, 5, 40, 0)
	if _, code := runRoot(t, "send", name, "--text", "seq 1 12", "--as", "agent"); code != 0 {
		t.Fatalf("send: code %d", code)
	}
	if _, code := runRoot(t, "wait", name, "--text", "12", "--timeout", "5s"); code != 0 {
		t.Fatalf("wait: code %d", code)
	}

	out, code := runRoot(t, "screen", name, "--history", "20")
	if code != 0 {
		t.Fatalf("screen --history: code %d", code)
	}
	if hasLine(screenLines(out), "1") {
		t.Fatalf("screen --history %q shows a scrolled-off line although history is off", out)
	}
}

// A broken REMU_HISTORY is a bad invocation, not a silent fallback.
func TestBadHistoryEnvIsAUsageError(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rmu-histen-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("REMU_HISTORY", "viel")

	name := "histenv"
	startHistorySessionForAppTest(t, name, 5, 40, 10)
	if _, code := runRoot(t, "send", name, "--text", "echo da", "--as", "agent"); code != 0 {
		t.Fatalf("send: code %d", code)
	}
	if _, code := runRoot(t, "wait", name, "--text", "da", "--timeout", "5s"); code != 0 {
		t.Fatalf("wait: code %d", code)
	}

	_, errText, code := runRootWithError(t, "screen", name, "--history", "5")
	if code != ExitCodeUsage {
		t.Fatalf("code %d, want %d; error %q", code, ExitCodeUsage, errText)
	}
	if !strings.Contains(errText, "REMU_HISTORY") {
		t.Fatalf("error %q does not name REMU_HISTORY", errText)
	}
}
