package app

import (
	"bytes"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/session"
)

// TestTmuxVerbsMirrorRemuCommands runs the five mapped verbs against a real
// session and compares each one with the remu call it stands for.
func TestTmuxVerbsMirrorRemuCommands(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rmu-tmux-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)

	name := "tmuxprobe"
	startSessionForAppTest(t, name)
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	// has-session agrees with the direct status.
	state, err := session.QueryStatus(paths, name)
	if err != nil || !state.Running {
		t.Fatalf("session not running: %v %+v", err, state)
	}
	if out, code := runRoot(t, "tmux", "has-session", "-t", name); code != 0 || out != "" {
		t.Fatalf("has-session: code %d output %q", code, out)
	}

	// capture-pane prints exactly the text the direct screen query returns.
	out, code := runRoot(t, "tmux", "capture-pane", "-t", name, "-p")
	if code != 0 {
		t.Fatalf("capture-pane: code %d", code)
	}
	screen, err := session.QueryScreen(paths, name)
	if err != nil {
		t.Fatalf("QueryScreen: %v", err)
	}
	if out != screen.Text {
		t.Fatalf("capture-pane %q differs from screen %q", out, screen.Text)
	}

	// send-keys types without an Enter of its own; the direct call sends the
	// same bytes.
	if _, code := runRoot(t, "tmux", "send-keys", "-t", name, "echo hallo", "Enter"); code != 0 {
		t.Fatalf("send-keys: code %d", code)
	}
	if _, code := runRoot(t, "tmux", "wait-for", "-t", name, "--text", "hallo", "--timeout", "3s"); code != 0 {
		t.Fatalf("wait-for --text: code %d", code)
	}
	if _, err := session.SendInput(paths, name, []byte("echo direkt\r"), false); err != nil {
		t.Fatalf("SendInput: %v", err)
	}
	if _, code := runRoot(t, "tmux", "wait-for", "-t", name, "--text", "direkt", "--timeout", "3s"); code != 0 {
		t.Fatalf("wait-for --text after direct send: code %d", code)
	}
	out, _ = runRoot(t, "tmux", "capture-pane", "-t", name)
	for _, want := range []string{"hallo", "direkt"} {
		if !strings.Contains(out, want) {
			t.Fatalf("capture-pane lost %q: %q", want, out)
		}
	}

	if _, code := runRoot(t, "tmux", "wait-for", "-t", name, "--idle", "300ms", "--timeout", "5s"); code != 0 {
		t.Fatalf("wait-for --idle: code %d", code)
	}

	// kill-session stops it, has-session then reports 1 like tmux.
	if _, code := runRoot(t, "tmux", "kill-session", "-t", name); code != 0 {
		t.Fatalf("kill-session: code %d", code)
	}
	waitUntilStopped(t, paths, name)
	if _, code := runRoot(t, "tmux", "has-session", "-t", name); code != 1 {
		t.Fatalf("has-session after kill: code %d, want 1", code)
	}

	// Unknown verbs and unknown sessions are tmux failures, not remu codes.
	if _, code := runRoot(t, "tmux", "attach-session"); code != ExitCodeUsage {
		t.Fatalf("unknown verb: code %d, want %d", code, ExitCodeUsage)
	}
	if _, code := runRoot(t, "tmux", "has-session", "-t", "gibtsnicht"); code != 1 {
		t.Fatalf("has-session for a missing session: code %d, want 1", code)
	}
}

func TestTmuxKeys(t *testing.T) {
	got, err := tmuxKeys([]string{"a", "Enter", "C-c", "Tab", "Escape", "BSpace", "C-A"})
	if err != nil {
		t.Fatalf("tmuxKeys: %v", err)
	}
	want := []byte{'a', '\r', 0x03, '\t', 0x1b, 0x7f, 0x01}
	if !bytes.Equal(got, want) {
		t.Fatalf("keys %v, want %v", got, want)
	}
}

// runRoot executes a whole CLI call in-process and returns stdout and status.
func runRoot(t *testing.T, args ...string) (string, int) {
	t.Helper()
	root := NewRootCmd()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), ExitCode(err)
}

func startSessionForAppTest(t *testing.T, name string) {
	t.Helper()
	startSessionConfigForAppTest(t, session.Config{
		Name:     name,
		Command:  []string{"/bin/sh"},
		NoPrompt: true,
		Rows:     10,
		Cols:     40,
	})
}

// startSessionConfigForAppTest starts a session in this process with a caller's
// config, for tests that need a size or a history ring of their own.
func startSessionConfigForAppTest(t *testing.T, cfg session.Config) {
	t.Helper()
	name := cfg.Name
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- session.RunDaemon(cfg)
	}()
	if err := session.WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}
	t.Cleanup(func() {
		// The daemon may already be gone (kill-session in the test). Signalling a
		// dead pid would hit this very test process, because the daemon runs as a
		// goroutine here.
		select {
		case <-errCh:
			return
		default:
		}
		if meta, err := session.ReadMetadata(paths.MetaPath); err == nil && meta.DaemonPID > 0 {
			if proc, err := os.FindProcess(meta.DaemonPID); err == nil {
				_ = proc.Signal(syscall.SIGTERM)
			}
		}
		select {
		case <-errCh:
		case <-time.After(3 * time.Second):
			t.Errorf("daemon did not exit")
		}
	})
}

func waitUntilStopped(t *testing.T, paths session.Paths, name string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if state, err := session.QueryStatus(paths, name); err != nil || !state.Running {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("session still running")
}
