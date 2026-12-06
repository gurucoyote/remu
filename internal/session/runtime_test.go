package session

import (
	"net"
	"os"
	"path/filepath"
	"slices"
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

	command, extraEnv, err := rt.prepareCommand([]string{"/bin/bash"})
	if err != nil {
		t.Fatalf("prepare command: %v", err)
	}
	if len(extraEnv) != 0 {
		t.Fatalf("extraEnv len = %d, want 0 for bash", len(extraEnv))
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
		"[remu:${REMU_SESSION}]",
	) {
		t.Fatalf("injected rcfile missing expected prompt content:\n%s", got)
	}
}

func TestPrepareCommandInjectsShEnv(t *testing.T) {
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

	command, extraEnv, err := rt.prepareCommand([]string{"/bin/sh"})
	if err != nil {
		t.Fatalf("prepare command: %v", err)
	}
	if len(command) != 1 || command[0] != "/bin/sh" {
		t.Fatalf("unexpected sh command: %#v", command)
	}
	if len(extraEnv) == 0 || !strings.HasPrefix(extraEnv[0], "ENV=") {
		t.Fatalf("missing ENV injection for sh: %#v", extraEnv)
	}

	envPath := strings.TrimPrefix(extraEnv[0], "ENV=")
	content, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatalf("read injected sh env: %v", err)
	}
	if got := string(content); got == "" || !containsAll(got,
		"REMU_ORIG_ENV",
		"[remu:${REMU_SESSION}]",
	) {
		t.Fatalf("injected sh env missing expected prompt content:\n%s", got)
	}
}

func TestPrepareCommandSkipsInjectionWhenNoPrompt(t *testing.T) {
	base := t.TempDir()
	rt := &runtime{
		paths: Paths{
			SessionDir: filepath.Join(base, "session"),
		},
		config: Config{
			Name:     "codex",
			NoPrompt: true,
		},
	}
	if err := EnsureDir(rt.paths.SessionDir); err != nil {
		t.Fatalf("ensure dir: %v", err)
	}

	command, extraEnv, err := rt.prepareCommand([]string{"/bin/sh"})
	if err != nil {
		t.Fatalf("prepare command: %v", err)
	}
	if len(command) != 1 || command[0] != "/bin/sh" {
		t.Fatalf("unexpected command with no-prompt: %#v", command)
	}
	if len(extraEnv) != 0 {
		t.Fatalf("extraEnv len = %d, want 0 when no-prompt is set", len(extraEnv))
	}
}

func TestBuildChildEnvNormalizesDumbTerm(t *testing.T) {
	t.Setenv("TERM", "dumb")

	env := buildChildEnv("codex", 24, 80)
	if !containsEnv(env, "TERM="+defaultTerm) {
		t.Fatalf("expected TERM=%s in child env, got %#v", defaultTerm, env)
	}
	if !containsEnv(env, "REMU_SESSION=codex") {
		t.Fatalf("expected REMU_SESSION in child env, got %#v", env)
	}
	if !containsEnv(env, "LINES=24") || !containsEnv(env, "COLUMNS=80") {
		t.Fatalf("expected size env in child env, got %#v", env)
	}
}

func TestBuildChildEnvPreservesUsableTerm(t *testing.T) {
	t.Setenv("TERM", "screen-256color")

	env := buildChildEnv("codex", 30, 100)
	if !containsEnv(env, "TERM=screen-256color") {
		t.Fatalf("expected TERM to be preserved, got %#v", env)
	}
	if !containsEnv(env, "LINES=30") || !containsEnv(env, "COLUMNS=100") {
		t.Fatalf("expected size env in child env, got %#v", env)
	}
}

func TestReadTailReturnsLastBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stream.rec")
	if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
		t.Fatalf("write record: %v", err)
	}

	got, err := readTail(path, 4)
	if err != nil {
		t.Fatalf("readTail: %v", err)
	}
	if string(got) != "6789" {
		t.Fatalf("readTail = %q, want %q", string(got), "6789")
	}
}

func TestReadTailReturnsWholeFileWhenShorterThanLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stream.rec")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatalf("write record: %v", err)
	}

	got, err := readTail(path, 64)
	if err != nil {
		t.Fatalf("readTail: %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("readTail = %q, want %q", string(got), "hello")
	}
}

func TestEnsureSocketAvailableRejectsLiveSession(t *testing.T) {
	// t.TempDir on macOS lives under /var/folders, long enough to break the
	// 104-byte socket path before the test reaches what it wants to check.
	base, err := os.MkdirTemp(shortTempRoot(), "rsock-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	socketPath := filepath.Join(base, "control.sock")
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	rt := &runtime{
		paths: Paths{
			SocketPath: socketPath,
		},
		config: Config{
			Name: "codex",
		},
	}
	if err := rt.ensureSocketAvailable(); err == nil {
		t.Fatal("ensureSocketAvailable returned nil, want error")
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

func containsEnv(env []string, needle string) bool {
	return slices.Contains(env, needle)
}
