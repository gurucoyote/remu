package session

import (
	"path/filepath"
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
