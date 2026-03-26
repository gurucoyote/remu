package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareCommandInjectsBashPromptRC(t *testing.T) {
	base := t.TempDir()
	rt := &runtime{
		paths: Paths{
			SessionDir: filepath.Join(base, "session"),
		},
		config: Config{
			Name: "codex",
		},
	}
	if err := EnsureDir(rt.paths.SessionDir); err != nil {
		t.Fatalf("ensure dir: %v", err)
	}

	command, err := rt.prepareCommand([]string{"/bin/bash"})
	if err != nil {
		t.Fatalf("prepare command: %v", err)
	}
	if len(command) != 4 {
		t.Fatalf("command len = %d, want 4", len(command))
	}
	if command[0] != "/bin/bash" || command[1] != "--rcfile" || command[3] != "-i" {
		t.Fatalf("unexpected injected command: %#v", command)
	}

	content, err := os.ReadFile(command[2])
	if err != nil {
		t.Fatalf("read injected rcfile: %v", err)
	}
	if len(content) == 0 {
		t.Fatal("injected rcfile is empty")
	}
	if got := string(content); got == "" || !containsAll(got,
		". \"$HOME/.bashrc\"",
		"[pty:${PTYSHARE_SESSION}]",
	) {
		t.Fatalf("injected rcfile missing expected prompt content:\n%s", got)
	}
}

func containsAll(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if !strings.Contains(haystack, needle) {
			return false
		}
	}
	return true
}
