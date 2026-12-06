package app

import (
	"os"
	"strings"
	"testing"
)

// TestSendRecordsOrigin: send --as agent leaves a mark a human can see with
// status, both as text and as JSON.
func TestSendRecordsOrigin(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rmu-mark-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)

	name := "markprobe"
	startSessionForAppTest(t, name)

	if _, code := runRoot(t, "send", name, "--text", "echo hallo", "--as", "agent"); code != 0 {
		t.Fatalf("send --as agent: code %d", code)
	}

	out, code := runRoot(t, "status", name)
	if code != 0 {
		t.Fatalf("status: code %d", code)
	}
	if !strings.Contains(out, "last input from agent") {
		t.Fatalf("status text %q does not name the origin", out)
	}

	out, code = runRoot(t, "status", name, "--json")
	if code != 0 {
		t.Fatalf("status --json: code %d", code)
	}
	if !strings.Contains(out, `"last_input_from": "agent"`) || !strings.Contains(out, `"last_input_at"`) {
		t.Fatalf("status --json %q does not carry the mark", out)
	}
}
