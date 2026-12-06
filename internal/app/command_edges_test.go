package app

import (
	"runtime"
	"strings"
	"testing"
)

// The version is what a bug report quotes, so it has to exist both as a command
// and as the conventional flag.
func TestVersionCommandAndFlag(t *testing.T) {
	deadSessionCache(t)

	for _, args := range [][]string{{"version"}, {"--version"}} {
		out, code := runRoot(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d", args, code)
		}
		if !strings.HasPrefix(out, "remu ") || !strings.Contains(out, runtime.GOOS+"/") {
			t.Fatalf("%v printed %q, want remu plus platform", args, out)
		}
	}
}

// A bare word on the root command used to answer "attach-or-create not
// implemented yet", which reads like a broken feature rather than a typo.
func TestUnknownCommandNamesBothReadings(t *testing.T) {
	deadSessionCache(t)

	out, errText, code := runRootWithError(t, "stats")
	if code != ExitCodeUsage {
		t.Fatalf("exit %d, want %d; error %q", code, ExitCodeUsage, errText)
	}
	if !strings.Contains(errText, "unknown command or session") || !strings.Contains(errText, "remu --help") {
		t.Fatalf("error %q neither names the reading nor points at the help", errText)
	}
	if out != "" {
		t.Fatalf("printed %q on stdout", out)
	}
}

func TestReplayWithoutRecordingExplains(t *testing.T) {
	deadSessionCache(t)

	_, errText, code := runRootWithError(t, "replay", "gibtsnicht")
	if code == 0 {
		t.Fatal("replay without a recording must fail")
	}
	if !strings.Contains(errText, "has no recording") {
		t.Fatalf("error %q does not say that nothing was recorded", errText)
	}
}

// rm on a missing session has to answer like the other session commands: exit 3
// and a wrapped session error, not a flattened string that maps to 1.
func TestRemoveMissingSessionExitsLikeAMissingSession(t *testing.T) {
	deadSessionCache(t)

	_, errText, code := runRootWithError(t, "rm", "gibtsnicht")
	if code != ExitCodeSessionMissing {
		t.Fatalf("exit %d, want %d; error %q", code, ExitCodeSessionMissing, errText)
	}
	if !strings.Contains(errText, "no session folder") {
		t.Fatalf("error %q does not name the missing folder", errText)
	}
}

// A name is one directory. Anything with a slash, a bare dot or two dots could
// reach outside the cache tree and, through rm, delete there.
func TestSessionNamesCannotLeaveTheCacheTree(t *testing.T) {
	deadSessionCache(t)

	cases := [][]string{
		{"start", "../ausbruch", "--", "/bin/sh"},
		{"rm", "../ausbruch"},
		{"status", "a/b"},
		{"screen", ".."},
	}
	for _, args := range cases {
		_, errText, code := runRootWithError(t, args...)
		if code != ExitCodeUsage {
			t.Fatalf("%v: exit %d, want %d; error %q", args, code, ExitCodeUsage, errText)
		}
		if !strings.Contains(errText, "not a plain name") {
			t.Fatalf("%v: error %q does not name the problem", args, errText)
		}
	}
}

// The README table is a promise: a missing name is a usage error, an unknown
// session is a missing session, in every command that takes one.
func TestExitCodesMatchTheTable(t *testing.T) {
	deadSessionCache(t)

	for _, command := range []string{"start", "new", "status", "screen", "attach", "replay", "clear"} {
		_, errText, code := runRootWithError(t, command)
		if code != ExitCodeUsage {
			t.Fatalf("%s without a name: exit %d, want %d; error %q", command, code, ExitCodeUsage, errText)
		}
	}

	for _, command := range []string{"status", "screen", "attach", "replay", "clear", "rm"} {
		_, errText, code := runRootWithError(t, command, "nichtvorhanden")
		if code != ExitCodeSessionMissing {
			t.Fatalf("%s on an unknown session: exit %d, want %d; error %q", command, code, ExitCodeSessionMissing, errText)
		}
	}
}
