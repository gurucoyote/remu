package app

import (
	"os"
	"strings"
	"testing"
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
