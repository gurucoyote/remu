package session

import (
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/stream"
	"github.com/gurucoyote/remu/internal/termstate"
)

func TestIntegrationEventsRecordResizeAndExit(t *testing.T) {
	setTempCacheHome(t)

	td := startSizedTestDaemon(t, uniqueTestSessionName("events-int"), []string{"/bin/sh"}, true, 10, 40)
	// The body waits for the daemon to exit and consumes errCh; stop only while
	// the session is still running, otherwise its own wait would block.
	defer func() {
		if running, err := SessionRunning(td.paths, td.name); err != nil || running {
			td.stop(t)
		}
	}()

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.ControllerClientID == "c1"
	})

	// 70 digits at 40 columns must wrap; that is the measured case from the
	// ticket, so the recording has to preserve both geometries.
	if err := c1.sendInput("printf '%070d\\n' 0\r"); err != nil {
		t.Fatalf("sendInput digits: %v", err)
	}
	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, strings.Repeat("0", 20))
	})

	if err := c1.sendResize(10, 100); err != nil {
		t.Fatalf("sendResize: %v", err)
	}
	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Cols == 100
	})

	if err := c1.sendInput("printf 'B%069d\\n' 0\r"); err != nil {
		t.Fatalf("sendInput B: %v", err)
	}
	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Cols == 100 && strings.Contains(snapshot.Text, "B0000")
	})

	if err := c1.sendInput("exit\r"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	select {
	case err := <-td.errCh:
		if err != nil {
			t.Fatalf("RunDaemon: %v", err)
		}
	case <-time.After(5 * time.Second):
		snapshot := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool { return true })
		t.Fatalf("daemon did not exit; screen: %q", snapshot.Text)
	}

	events, err := stream.ReadEventsWithOutput(td.paths.EventsPath, td.paths.RecordPath)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("no events recorded")
	}

	var sawResize100, sawExit bool
	for _, ev := range events {
		if ev.Timestamp.IsZero() {
			t.Fatalf("event %q without timestamp", ev.Type)
		}
		if ev.Type == stream.EventResize && ev.Cols == 100 {
			sawResize100 = true
		}
		if ev.Type == stream.EventExit {
			sawExit = true
			if ev.Code == nil || *ev.Code != 0 {
				t.Fatalf("exit event code %v, want 0", ev.Code)
			}
		}
	}
	if !sawResize100 {
		t.Fatal("no resize event for 100 columns")
	}
	if !sawExit {
		t.Fatal("no exit event")
	}

	segments := termstate.ReconstructSegments(events, 10, 40)
	var at40, at100 *termstate.Segment
	for i := range segments {
		segment := &segments[i]
		if segment.Snapshot.Text == "" {
			continue
		}
		switch segment.Cols {
		case 40:
			if at40 == nil {
				at40 = segment
			}
		case 100:
			at100 = segment
		}
	}

	if at40 == nil {
		t.Fatal("no reconstructed 40-column segment")
	}
	if !lineOfLength(at40.Snapshot.Text, 40) {
		t.Fatalf("expected a 40-character wrapped line at 40 columns, got %q", at40.Snapshot.Text)
	}
	if at100 == nil {
		t.Fatal("no reconstructed 100-column segment")
	}
	if !strings.Contains(at100.Snapshot.Text, "B"+strings.Repeat("0", 69)) {
		t.Fatalf("expected the 70-character line unwrapped at 100 columns, got %q", at100.Snapshot.Text)
	}
}

func lineOfLength(text string, length int) bool {
	for line := range strings.SplitSeq(text, "\n") {
		if len([]rune(line)) == length {
			return true
		}
	}
	return false
}
