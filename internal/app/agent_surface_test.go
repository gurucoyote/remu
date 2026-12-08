package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// freshCacheHome gives a test its own session tree with a short path: a socket
// path is limited to about 107 bytes, and t.TempDir's name plus a long test name
// would cross that line.
func freshCacheHome(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("", "remu-cache-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("REMU_CACHE_HOME", dir)
}

func TestParseScreenArgs(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want screenPlan
		err  string
	}{
		{
			name: "list",
			args: []string{"-ls"},
			want: screenPlan{Mode: screenList},
		},
		{
			name: "detached start with command",
			args: []string{"-dmS", "build", "make", "test"},
			want: screenPlan{Mode: screenStart, Session: "build", Child: []string{"make", "test"}},
		},
		{
			name: "the child keeps its own flags",
			args: []string{"-dmS", "build", "/bin/sh", "-c", "make test"},
			want: screenPlan{Mode: screenStart, Session: "build", Child: []string{"/bin/sh", "-c", "make test"}},
		},
		{
			name: "a child flag that looks like help is not ours",
			args: []string{"-dmS", "build", "--help"},
			want: screenPlan{Mode: screenStart, Session: "build", Child: []string{"--help"}},
		},
		{
			name: "combined dmS with attached name",
			args: []string{"-dmSbuild"},
			want: screenPlan{Mode: screenStart, Session: "build"},
		},
		{
			name: "stuff",
			args: []string{"-S", "build", "-X", "stuff", "make all\n"},
			want: screenPlan{Mode: screenStuff, Session: "build", Text: "make all\n"},
		},
		{
			name: "stuff ignores a pane target",
			args: []string{"-S", "build", "-p", "0", "-X", "stuff", "x"},
			want: screenPlan{Mode: screenStuff, Session: "build", Text: "x"},
		},
		{
			name: "hardcopy to a file",
			args: []string{"-S", "build", "-X", "hardcopy", "/tmp/copy.txt"},
			want: screenPlan{Mode: screenHardcopy, Session: "build", File: "/tmp/copy.txt"},
		},
		{
			name: "quit",
			args: []string{"-S", "build", "-X", "quit"},
			want: screenPlan{Mode: screenQuit, Session: "build"},
		},
		{
			name: "attach is refused with the remu spelling",
			args: []string{"-r", "build"},
			err:  "remu attach",
		},
		{
			name: "unknown flag",
			args: []string{"-L"},
			err:  "unknown screen flag",
		},
		{
			name: "unknown -X command",
			args: []string{"-S", "build", "-X", "split"},
			err:  "unknown screen -X command",
		},
		{
			name: "-X without a session",
			args: []string{"-X", "stuff", "x"},
			err:  "-X needs -S",
		},
		{
			name: "nothing at all",
			args: nil,
			err:  "nothing to do",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseScreenArgs(c.args)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("error = %v, want %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			// Size comes from the test terminal, if any; it is not the subject.
			got.Rows, got.Cols = 0, 0
			if got.Mode != c.want.Mode || got.Session != c.want.Session ||
				got.Text != c.want.Text || got.File != c.want.File ||
				strings.Join(got.Child, "\x00") != strings.Join(c.want.Child, "\x00") {
				t.Fatalf("plan = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestScreenShimStuffHardcopyQuit(t *testing.T) {
	freshCacheHome(t)
	name := "scr1"
	startSessionForAppTest(t, name)

	out, code := runRoot(t, "screen-compat", "-ls")
	if code != 0 || !strings.Contains(out, name) {
		t.Fatalf("-ls: code %d out %q", code, out)
	}

	if _, code := runRoot(t, "screen-compat", "-S", name, "-p", "0", "-X", "stuff", "echo hello\r"); code != 0 {
		t.Fatalf("stuff: code %d", code)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		screen, _ := runRoot(t, "screen", name)
		if strings.Contains(screen, "hello") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("child never showed the text: %q", screen)
		}
		time.Sleep(20 * time.Millisecond)
	}

	copyPath := filepath.Join(t.TempDir(), "hardcopy.txt")
	if _, code := runRoot(t, "screen-compat", "-S", name, "-X", "hardcopy", copyPath); code != 0 {
		t.Fatalf("hardcopy: code %d", code)
	}
	data, err := os.ReadFile(copyPath)
	if err != nil {
		t.Fatalf("read hardcopy: %v", err)
	}
	if !strings.Contains(string(data), "hello") {
		t.Fatalf("hardcopy %q lacks the text", data)
	}

	if _, code := runRoot(t, "screen-compat", "-S", name, "-X", "quit"); code != 0 {
		t.Fatalf("quit: code %d", code)
	}
	status, _ := runRoot(t, "status", name)
	if !strings.Contains(status, "stopped") {
		t.Fatalf("session after quit: %q", status)
	}
}

// Without sessions screen -ls says so and exits 1, like the original.
func TestScreenShimListEmpty(t *testing.T) {
	freshCacheHome(t)
	out, errOut, code := runRootWithError(t, "screen-compat", "-ls")
	if code != 1 || !strings.Contains(out+errOut, "no sockets") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
}

func TestTmuxListSessions(t *testing.T) {
	freshCacheHome(t)
	if out, errOut, code := runRootWithError(t, "tmux", "list-sessions"); code != 1 || !strings.Contains(out+errOut, "no session") {
		t.Fatalf("empty list: code %d out %q err %q", code, out, errOut)
	}

	startSessionForAppTest(t, "live1")
	out, code := runRoot(t, "tmux", "list-sessions")
	if code != 0 || !strings.Contains(out, "live1: running") {
		t.Fatalf("list: code %d out %q", code, out)
	}
}

func TestTmuxSendKeysLiteral(t *testing.T) {
	freshCacheHome(t)
	name := "lit1"
	startSessionForAppTest(t, name)

	if _, code := runRoot(t, "tmux", "send-keys", "-l", "-t", name, "Enter"); code != 0 {
		t.Fatalf("send-keys -l: code %d", code)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		screen, _ := runRoot(t, "screen", name)
		if strings.Contains(screen, "Enter") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the word Enter never reached the child: %q", screen)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestTmuxRefusesWindowsAndPanes(t *testing.T) {
	freshCacheHome(t)
	for _, verb := range []string{"new-window", "split-window", "select-pane", "list-panes"} {
		out, errOut, code := runRootWithError(t, "tmux", verb, "-t", "whatever", "-h")
		if code != 2 {
			t.Fatalf("%s: code %d, want 2", verb, code)
		}
		combined := out + errOut
		if !strings.Contains(combined, "one screen per session") || !strings.Contains(combined, verb) {
			t.Fatalf("%s: message %q does not explain the refusal", verb, combined)
		}
	}
}

func TestTmuxNewSessionNeedsAName(t *testing.T) {
	freshCacheHome(t)
	_, code := runRoot(t, "tmux", "new-session", "-d", "sleep 1")
	if code != 2 {
		t.Fatalf("code %d, want a usage error", code)
	}
}

func TestTmuxShellCommand(t *testing.T) {
	t.Setenv("SHELL", "/bin/bash")
	if got := tmuxShellCommand(nil); got != nil {
		t.Fatalf("no words should mean the default shell, got %v", got)
	}
	got := tmuxShellCommand([]string{"printf", "a b"})
	want := []string{"/bin/bash", "-c", "printf a b"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestArgsForProgram(t *testing.T) {
	cases := []struct {
		program string
		args    []string
		want    []string
	}{
		{"/usr/bin/remu", []string{"list"}, []string{"list"}},
		{"/home/m/bin/tmux", []string{"has-session", "-t", "x"}, []string{"tmux", "has-session", "-t", "x"}},
		{"/home/m/bin/screen", []string{"-ls"}, []string{"screen-compat", "-ls"}},
		{"tmux.exe", []string{"list-sessions"}, []string{"tmux", "list-sessions"}},
	}
	for _, c := range cases {
		got := ArgsForProgram(c.program, c.args)
		if strings.Join(got, "\x00") != strings.Join(c.want, "\x00") {
			t.Fatalf("ArgsForProgram(%q, %v) = %v, want %v", c.program, c.args, got, c.want)
		}
	}
}
