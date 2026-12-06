package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A socket outside the cache tree is a complete address: the other files are
// looked up next to it, never in the cache dir.
func TestResolvePathsWithSocket(t *testing.T) {
	setTempCacheHome(t)

	socket := filepath.Join("/srv", "share", "control.sock")
	paths, err := ResolvePathsWith("demo", socket)
	if err != nil {
		t.Fatalf("ResolvePathsWith: %v", err)
	}

	if paths.SocketPath != socket {
		t.Fatalf("socket %q, want %q", paths.SocketPath, socket)
	}
	if want := filepath.Join("/srv", "share"); paths.SessionDir != want {
		t.Fatalf("session dir %q, want %q", paths.SessionDir, want)
	}
	if want := filepath.Join("/srv", "share", "session.json"); paths.MetaPath != want {
		t.Fatalf("metadata %q, want %q", paths.MetaPath, want)
	}
	if want := filepath.Join("/srv", "share", "stream.rec"); paths.RecordPath != want {
		t.Fatalf("record %q, want %q", paths.RecordPath, want)
	}
	if want := filepath.Join("/srv", "share", "events.jsonl"); paths.EventsPath != want {
		t.Fatalf("events %q, want %q", paths.EventsPath, want)
	}

	// An empty address keeps the cache layout, and the process-wide override is
	// what ResolvePaths reads.
	plain, err := ResolvePathsWith("demo", "")
	if err != nil {
		t.Fatalf("ResolvePathsWith without socket: %v", err)
	}
	base, err := DefaultBaseDir()
	if err != nil {
		t.Fatalf("DefaultBaseDir: %v", err)
	}
	if want := filepath.Join(base, "demo", "control.sock"); plain.SocketPath != want {
		t.Fatalf("socket %q, want %q", plain.SocketPath, want)
	}

	SetSocketOverride(socket)
	t.Cleanup(func() { SetSocketOverride("") })
	overridden, err := ResolvePaths("demo")
	if err != nil {
		t.Fatalf("ResolvePaths with override: %v", err)
	}
	if overridden.SocketPath != socket {
		t.Fatalf("override not used: socket %q, want %q", overridden.SocketPath, socket)
	}
}

// A start that fails before the socket exists leaves only the daemon log; the
// last line is what the user has to see.
func TestDaemonLogTail(t *testing.T) {
	dir := tempDir(t)
	paths := Paths{SessionDir: dir}
	if got := DaemonLogTail(paths); got != "" {
		t.Fatalf("missing log returned %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "daemon.log"), []byte("remu: first\nremu: listen unix /x/control.sock: bind: invalid argument\n\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	want := "listen unix /x/control.sock: bind: invalid argument"
	if got := DaemonLogTail(paths); got != want {
		t.Fatalf("tail %q, want %q", got, want)
	}
}

func TestValidateSessionName(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "../ausbruch", "a/b", "x\x00y", strings.Repeat("n", 65)} {
		if err := ValidateSessionName(bad); !errors.Is(err, ErrInvalidSessionName) {
			t.Fatalf("%q: error %v, want ErrInvalidSessionName", bad, err)
		}
	}
	for _, good := range []string{"g", "demo-1", "s.2026", "a_b"} {
		if err := ValidateSessionName(good); err != nil {
			t.Fatalf("%q rejected: %v", good, err)
		}
	}
}
