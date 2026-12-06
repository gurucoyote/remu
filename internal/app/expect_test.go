package app

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestExpectIsTheScriptMode walks the five answers a script depends on: matched,
// rejected, timed out, missing session and a wrong call.
func TestExpectIsTheScriptMode(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rmu-expect-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)

	name := "expectprobe"
	startSessionForAppTest(t, name)

	// Send and match in one call.
	out, code := runRoot(t, "expect", name, "--send", "echo hallo", "--wait", "hallo", "--timeout", "5s")
	if code != 0 {
		t.Fatalf("expect send+wait: code %d output %q", code, out)
	}
	if !strings.Contains(out, "matched") {
		t.Fatalf("expect output %q does not report a match", out)
	}

	// The versioned answer for agents.
	out, code = runRoot(t, "expect", name, "--wait", "hallo", "--json", "--timeout", "5s")
	if code != 0 || !strings.Contains(out, `"version": 1`) || !strings.Contains(out, `"matched": true`) {
		t.Fatalf("expect --json: code %d output %q", code, out)
	}

	// The forbidden text wins over a match, so a script cannot read a failure as
	// success.
	out, code = runRoot(t, "expect", name, "--send", "printf 'BOOM\\n'", "--wait", "BOOM", "--reject", "BOOM", "--timeout", "5s")
	if code != 1 {
		t.Fatalf("expect reject: code %d, want 1 (output %q)", code, out)
	}

	// Timeout is its own code, not a generic failure.
	if _, code := runRoot(t, "expect", name, "--wait", "gibtsnicht", "--timeout", "300ms"); code != ExitCodeTimeout {
		t.Fatalf("expect timeout: code %d, want %d", code, ExitCodeTimeout)
	}

	// Missing session and wrong call keep their codes.
	if _, code := runRoot(t, "expect", "gibtsnicht", "--wait", "x"); code != ExitCodeSessionMissing {
		t.Fatalf("expect missing session: code %d, want %d", code, ExitCodeSessionMissing)
	}
	if _, code := runRoot(t, "expect", name, "--send", "x"); code != ExitCodeUsage {
		t.Fatalf("expect without --wait: code %d, want %d", code, ExitCodeUsage)
	}
}

// A stopped session cannot change any more, so expect answers 3 at once instead
// of burning its timeout, and an empty pattern is refused up front.
func TestExpectStoppedSessionFailsFast(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rmu-expect-stop-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)

	name := "expectstopped"
	startSessionForAppTest(t, name)
	if _, code := runRoot(t, "tmux", "kill-session", "-t", name); code != 0 {
		t.Fatalf("kill-session: code %d", code)
	}

	started := time.Now()
	_, errText, code := runRootWithError(t, "expect", name, "--wait", "kommt_nie", "--timeout", "5s")
	if code != ExitCodeSessionMissing {
		t.Fatalf("expect on a stopped session: code %d, want %d; error %q", code, ExitCodeSessionMissing, errText)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("expect waited %s instead of answering at once", elapsed)
	}

	if _, _, code := runRootWithError(t, "expect", name, "--wait", ""); code != ExitCodeUsage {
		t.Fatalf("empty --wait: code %d, want %d", code, ExitCodeUsage)
	}
}
