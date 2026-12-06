package session

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/stream"
)

// startRecordTestDaemon starts a session with an explicit Config, so a test can
// leave Record at its zero value and see the real default.
func startRecordTestDaemon(t *testing.T, name string, command []string, cfg Config) *testDaemon {
	t.Helper()

	paths, err := ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	cfg.Name = name
	cfg.Command = command
	cfg.NoPrompt = true
	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(cfg)
	}()
	if err := WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}
	return &testDaemon{name: name, paths: paths, errCh: errCh}
}

func recordFileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Size()
}

// A session without Record writes nothing at all: the screen works, the files
// do not exist. This is the privacy default, not an optimisation.
func TestRecordingIsOffByDefault(t *testing.T) {
	setTempCacheHome(t)
	name := uniqueTestSessionName("no-record")
	td := startRecordTestDaemon(t, name, []string{"/bin/sh", "-c", "printf 'live-ohne-spur\\n'; sleep 5"}, Config{})
	t.Cleanup(func() { td.stop(t) })

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "live-ohne-spur")
	})

	status, err := QueryStatus(td.paths, name)
	if err != nil {
		t.Fatalf("QueryStatus: %v", err)
	}
	if status.Recording {
		t.Fatal("status says recording although the session started without it")
	}
	for _, path := range []string{td.paths.RecordPath, td.paths.EventsPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s exists although recording is off: %v", path, err)
		}
	}
}

// record on/off changes a running session without touching it, and the bytes
// that were never recorded are written down as a gap.
func TestRecordSwitchesAtRuntime(t *testing.T) {
	setTempCacheHome(t)
	name := uniqueTestSessionName("record-switch")
	td := startRecordTestDaemon(t, name, []string{"/bin/sh", "-c", "while read line; do echo got-$line; done"}, Config{})
	t.Cleanup(func() { td.stop(t) })

	write := func(text string) {
		t.Helper()
		if _, err := SendInputFrom(td.paths, td.name, []byte(text+"\r"), false, "test"); err != nil {
			t.Fatalf("send %q: %v", text, err)
		}
	}

	write("vorher")
	if _, err := os.Stat(td.paths.RecordPath); !os.IsNotExist(err) {
		t.Fatalf("recording wrote before it was switched on: %v", err)
	}

	resp, err := SetRecording(td.paths, td.name, true)
	if err != nil {
		t.Fatalf("record on: %v", err)
	}
	if !resp.Recording {
		t.Fatal("record on answered with recording off")
	}

	write("drin")
	waitForFileContains(t, td.paths.RecordPath, "got-drin")
	before := recordFileSize(t, td.paths.RecordPath)

	if _, err := SetRecording(td.paths, td.name, false); err != nil {
		t.Fatalf("record off: %v", err)
	}
	write("aus")
	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "got-aus")
	})
	// The screen shows the reply, so the bytes have arrived; the file must not
	// have taken them.
	if after := recordFileSize(t, td.paths.RecordPath); after != before {
		t.Fatalf("recording grew while off: %d -> %d bytes", before, after)
	}

	if _, err := SetRecording(td.paths, td.name, true); err != nil {
		t.Fatalf("record on again: %v", err)
	}
	write("wieder")
	waitForFileContains(t, td.paths.RecordPath, "got-wieder")

	events, err := stream.ReadEvents(td.paths.EventsPath)
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	var gap int
	for _, ev := range events {
		if ev.Type == stream.EventRecordOn {
			gap += ev.Bytes
		}
	}
	if gap == 0 {
		t.Fatal("record_on after a gap carries no byte count; a replay would pretend the time was empty")
	}
}

// The cap counts per run. A session whose file is already at the limit must
// record again on the next start instead of stopping at the first byte.
func TestRecordCapCountsPerRun(t *testing.T) {
	setTempCacheHome(t)
	name := uniqueTestSessionName("record-cap-run")
	const limit = 200

	td := startRecordTestDaemon(t, name, []string{"/bin/sh", "-c", "i=0; while [ $i -lt 40 ]; do echo line-$i; i=$((i+1)); done; sleep 0.5"}, Config{Record: true, RecordMaxBytes: limit})
	waitForDaemonExit(t, td.errCh)

	if size := recordFileSize(t, td.paths.RecordPath); size != limit {
		t.Fatalf("first run recorded %d bytes, want exactly the cap %d", size, limit)
	}

	// Same name, file already at the cap: the new run gets its own budget.
	td2 := startRecordTestDaemon(t, name, []string{"/bin/sh", "-c", "printf 'zweiter-lauf\\n'; sleep 0.5"}, Config{Record: true, RecordMaxBytes: limit})
	waitForFileContains(t, td2.paths.RecordPath, "zweiter-lauf")
	waitForDaemonExit(t, td2.errCh)

	if size := recordFileSize(t, td2.paths.RecordPath); size <= limit {
		t.Fatalf("second run grew the file to %d bytes, want more than %d: the cap was not reset", size, limit)
	}
}
