package app

import (
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/session"
)

// waitStopped polls until the session's child has exited and its metadata says
// so. A stopped session keeps its folder, which is exactly the case attach now
// has to refuse.
func waitStopped(t *testing.T, name string) session.Metadata {
	t.Helper()
	paths, err := session.ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if meta, err := session.ReadMetadata(paths.MetaPath); err == nil && meta.ExitCode != nil {
			return meta
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("session %q never reached a stopped state", name)
	return session.Metadata{}
}

// A stopped session with a recording: attach prints the last screen and refuses
// with the child's exit status instead of starting something new.
func TestAttachRefusesStoppedSessionWithRecording(t *testing.T) {
	freshCacheHome(t)
	name := "stopped-rec"
	startSessionConfigForAppTest(t, session.Config{
		Name:     name,
		Command:  []string{"/bin/sh", "-c", "sleep 0.3; echo goodbye-screen; exit 7"},
		NoPrompt: true,
		Rows:     10,
		Cols:     40,
		Record:   true,
	})
	waitStopped(t, name)

	out, errOut, code := runRootWithError(t, "attach", name)
	if code != ExitCodeSessionMissing {
		t.Fatalf("code %d, want %d", code, ExitCodeSessionMissing)
	}
	if !strings.Contains(out, "goodbye-screen") {
		t.Fatalf("old screen not shown, stdout %q", out)
	}
	for _, want := range []string{"exited with 7", "--restart " + name} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("message %q lacks %q", errOut, want)
		}
	}
	if running, _ := sessionRunningForTest(name); running {
		t.Fatal("attach restarted the session without asking")
	}
}

// Without a recording there is nothing to show, and the message says so rather
// than pretending the session had no output.
func TestAttachRefusesStoppedSessionWithoutRecording(t *testing.T) {
	freshCacheHome(t)
	name := "stopped-plain"
	startSessionConfigForAppTest(t, session.Config{
		Name:     name,
		Command:  []string{"/bin/sh", "-c", "sleep 0.3; exit 3"},
		NoPrompt: true,
		Rows:     10,
		Cols:     40,
	})
	waitStopped(t, name)

	out, errOut, code := runRootWithError(t, "attach", name)
	if code != ExitCodeSessionMissing {
		t.Fatalf("code %d, want %d", code, ExitCodeSessionMissing)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("no recording, but stdout showed %q", out)
	}
	for _, want := range []string{"exited with 3", "no recording", "--restart " + name} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("message %q lacks %q", errOut, want)
		}
	}
}

// --restart keeps the old behaviour and is the only way there: the call no
// longer refuses. The daemon itself cannot start here - SpawnDaemon runs the
// test binary - so this checks the decision and the replay notice, and the
// running daemon is covered by the binary probe.
func TestAttachRestartIsAnExplicitRequest(t *testing.T) {
	freshCacheHome(t)
	name := "restart-me"
	startSessionConfigForAppTest(t, session.Config{
		Name:     name,
		Command:  []string{"/bin/sh", "-c", "sleep 2"},
		NoPrompt: true,
		Rows:     10,
		Cols:     40,
	})
	if _, code := runRoot(t, "kill", name); code != 0 {
		t.Fatalf("kill: code %d", code)
	}
	waitStopped(t, name)

	_, errOut, code := runRootWithError(t, "attach", "--restart", name)
	if code == ExitCodeSessionMissing {
		t.Fatalf("--restart refused the stopped session: %q", errOut)
	}
	if !strings.Contains(errOut, "starting it again without a replay") {
		t.Fatalf("--restart did not take the restart path: %q", errOut)
	}
}

// A held session still has a live daemon and a screen to read: attach must go
// there instead of refusing with a restart hint.
func TestAttachDoesNotRefuseHeldSession(t *testing.T) {
	freshCacheHome(t)
	name := "held-one"
	startSessionConfigForAppTest(t, session.Config{
		Name:     name,
		Command:  []string{"/bin/sh", "-c", "sleep 0.3; exit 0"},
		NoPrompt: true,
		Rows:     10,
		Cols:     40,
		Hold:     true,
	})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if out, _ := runRoot(t, "status", name); strings.Contains(out, "held") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if out, _ := runRoot(t, "status", name); !strings.Contains(out, "held") {
		t.Fatalf("session never became held: %q", out)
	}

	_, errOut, code := runRootWithError(t, "attach", name)
	if code == ExitCodeSessionMissing {
		t.Fatalf("a held session was refused: %q", errOut)
	}
	if strings.Contains(errOut, "--restart") {
		t.Fatalf("a held session got the restart hint: %q", errOut)
	}
}

func sessionRunningForTest(name string) (bool, error) {
	paths, err := session.ResolvePaths(name)
	if err != nil {
		return false, err
	}
	state, err := session.QueryStatus(paths, name)
	if err != nil {
		return false, err
	}
	return state.Running, nil
}
