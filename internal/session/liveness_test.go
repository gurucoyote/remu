package session

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestDaemonAliveAcceptsTheRunningProcess(t *testing.T) {
	if !DaemonAlive(os.Getpid()) {
		t.Fatalf("own pid %d is reported as dead", os.Getpid())
	}
}

func TestDaemonAliveRejectsAnUnusedPID(t *testing.T) {
	// Above the default pid_max on Linux, so no process can hold it.
	if DaemonAlive(1 << 22) {
		t.Fatal("unused pid reported as alive")
	}
}

// A zombie is still in the process table but owns nothing. Counting it as alive
// is exactly how a crashed daemon came to look like a running session.
func TestDaemonAliveTreatsAZombieChildAsGone(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start a child: %v", err)
	}
	defer cmd.Wait()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !DaemonAlive(cmd.Process.Pid) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("zombie child %d still counts as alive", cmd.Process.Pid)
}
