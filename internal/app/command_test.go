package app

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/gurucoyote/remu/internal/session"
)

// A harness embeds remu instead of starting it: Command must answer with the
// exit code and write to the streams it was given, and never call os.Exit.
func TestCommandRunsInProcess(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Command([]string{"version"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("version: exit %d, stderr %q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "remu") {
		t.Fatalf("version printed %q", out.String())
	}

	out.Reset()
	errOut.Reset()
	code := Command([]string{"status"}, strings.NewReader(""), &out, &errOut)
	if code != ExitCodeUsage {
		t.Fatalf("status without a name: exit %d, want %d", code, ExitCodeUsage)
	}
	if !strings.Contains(errOut.String(), "session name is required") {
		t.Fatalf("stderr %q does not explain the missing name", errOut.String())
	}

	dir, err := os.MkdirTemp("/tmp", "rmu-command-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("REMU_CACHE_HOME", dir)
	t.Setenv("XDG_CACHE_HOME", "")
	paths, err := session.ResolvePaths("cacheprobe")
	if err != nil {
		t.Fatalf("ResolvePaths with REMU_CACHE_HOME: %v", err)
	}
	if !strings.HasPrefix(paths.SessionDir, dir) {
		t.Fatalf("session dir %q is not under REMU_CACHE_HOME %q", paths.SessionDir, dir)
	}
}
