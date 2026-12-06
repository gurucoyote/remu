package remu_test

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	remu "github.com/gurucoyote/remu"
)

// A harness embeds remu: start the daemon in the process, type text, read the
// screen, stop without a signal. This is the lait shape, proven end to end.
func TestSessionRunsInTheCallersProcess(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "remu-lib-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	s, err := remu.Start(remu.Config{
		Name:      "libprobe",
		Command:   []string{"/bin/sh", "-c", "printf 'bereit\\n'; while read line; do echo \"gesehen: $line\"; done"},
		CacheHome: dir,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Stop() })

	if _, err := s.WaitText(context.Background(), "bereit", 3*time.Second); err != nil {
		t.Fatalf("WaitText: %v", err)
	}
	if err := s.Send("hallo"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	match, err := s.WaitText(context.Background(), "gesehen: hallo", 3*time.Second)
	if err != nil {
		t.Fatalf("WaitText after send: %v", err)
	}
	if match.Line < 1 || match.Column < 1 {
		t.Fatalf("match %+v has no position", match)
	}
	snap, err := s.Screen()
	if err != nil {
		t.Fatalf("Screen: %v", err)
	}
	if !strings.Contains(snap.Text, "gesehen: hallo") {
		t.Fatalf("screen %q does not hold the answer", snap.Text)
	}

	if err := s.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, err := os.Stat(dir + "/remu/sessions/" + s.Name() + "/control.sock"); !os.IsNotExist(err) {
		t.Fatalf("socket survived the stop (err %v)", err)
	}
	if _, err := s.WaitText(context.Background(), "nie", 100*time.Millisecond); err == nil {
		t.Fatal("a screen after stop should not answer")
	}
}

// If the harness dies without Stop, the child must not linger: closing the PTY
// master sends SIGHUP to the pty session, and the child goes with it.
func TestChildEndsWithTheHarness(t *testing.T) {
	if os.Getenv("REMU_LIB_HELPER") == "" {
		dir, err := os.MkdirTemp("/tmp", "remu-harness-")
		if err != nil {
			t.Fatalf("MkdirTemp: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })

		cmd := exec.Command(os.Args[0], "-test.run=TestChildEndsWithTheHarness", "-test.v")
		cmd.Env = append(os.Environ(), "REMU_LIB_HELPER=1", "REMU_CACHE_HOME="+dir)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatalf("StdoutPipe: %v", err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatalf("Start helper: %v", err)
		}

		var childPID int
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "child-pid: ") {
				childPID, _ = strconv.Atoi(strings.TrimPrefix(line, "child-pid: "))
				break
			}
		}
		if childPID == 0 {
			_ = cmd.Process.Kill()
			t.Fatal("helper did not report a child pid")
		}

		// The harness dies the hard way, as a crashed process would.
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()

		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if err := syscall.Kill(childPID, 0); err != syscall.ESRCH {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return
		}
		_ = syscall.Kill(childPID, syscall.SIGKILL)
		t.Fatalf("child %d still lives after the harness was killed", childPID)
	}

	dir := os.Getenv("REMU_CACHE_HOME")
	s, err := remu.Start(remu.Config{Name: "harness", Command: []string{"/bin/sh", "-c", "sleep 30"}, CacheHome: dir})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	status, err := s.Status()
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	os.Stdout.WriteString("child-pid: " + strconv.Itoa(status.PID) + "\n")
	select {}
}

// The child a harness is expected to pick: a shell that brings its own
// confinement. Set REMU_TEST_SHELL to such a binary (an akmesh-shell, for
// example) to run this; without it the test says so and stops.
func TestLibraryStartsWithAConfiningShell(t *testing.T) {
	shell := os.Getenv("REMU_TEST_SHELL")
	if shell == "" {
		t.Skip("set REMU_TEST_SHELL to a shell binary to run this test")
	}
	if _, err := os.Stat(shell); err != nil {
		t.Skipf("REMU_TEST_SHELL %q is not there", shell)
	}
	dir, err := os.MkdirTemp("/tmp", "remu-akmesh-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	s, err := remu.Start(remu.Config{Name: "akmesh", Command: []string{shell, "sh"}, CacheHome: dir})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Stop() })
	if err := s.Send("echo kette-ok"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if _, err := s.WaitText(context.Background(), "kette-ok", 5*time.Second); err != nil {
		t.Fatalf("WaitText: %v", err)
	}
	snap, err := s.Screen()
	if err != nil {
		t.Fatalf("Screen: %v", err)
	}
	if !strings.Contains(snap.Text, "echo kette-ok") {
		t.Fatalf("the screen does not show the typed command: %q", snap.Text)
	}
}
