package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/stream"
	"github.com/gurucoyote/remu/internal/termstate"
)

type testDaemon struct {
	name  string
	paths Paths
	errCh chan error
}

type attachedTestClient struct {
	id       string
	conn     net.Conn
	dec      *json.Decoder
	outputMu sync.Mutex
	output   []byte
}

func TestIntegrationControlHandoffAndReturn(t *testing.T) {
	setTempCacheHome(t)

	td := startTestDaemon(t, uniqueTestSessionName("handoff-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()
	c2 := attachTestClient(t, td.paths, td.name, "c2", false, true)
	defer c2.close()

	waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.Running && state.ControllerClientID == "c1" && len(state.Clients) == 2
	})

	if err := SendAcquire(td.paths, td.name, "c2", true); err != nil {
		t.Fatalf("SendAcquire: %v", err)
	}
	waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.ControllerClientID == "c2"
	})

	if err := SendRelease(td.paths, td.name, "c2"); err != nil {
		t.Fatalf("SendRelease: %v", err)
	}
	waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.ControllerClientID == "c1"
	})

	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationFreshAttachReceivesRecentPromptOutput(t *testing.T) {
	setTempCacheHome(t)

	command := []string{"/bin/sh", "-c", "printf 'Enter token: '; IFS= read -r token; printf 'got:%s\\n' \"$token\"; sleep 5"}
	td := startTestDaemon(t, uniqueTestSessionName("attach-backlog-int"), command, true)
	defer td.stop(t)

	waitForFileContains(t, td.paths.RecordPath, "Enter token: ")

	conn, err := DialControl(td.paths.SocketPath)
	if err != nil {
		t.Fatalf("DialControl: %v", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("SetDeadline: %v", err)
	}
	if err := SendJSON(conn, protocol.AttachRequest{
		Type:        protocol.MessageAttachReq,
		Session:     td.name,
		ClientID:    "viewer",
		WantControl: false,
		Size:        protocol.Size{Rows: 24, Cols: 80},
	}); err != nil {
		t.Fatalf("SendJSON attach: %v", err)
	}

	resp, err := ReadJSON[protocol.AttachResponse](conn)
	if err != nil {
		t.Fatalf("ReadJSON attach response: %v", err)
	}
	if !resp.OK {
		t.Fatalf("attach response not ok: %+v", resp)
	}

	msg, err := ReadJSON[protocol.OutputMessage](conn)
	if err != nil {
		t.Fatalf("ReadJSON output message: %v", err)
	}
	if !strings.Contains(string(msg.Payload), "Enter token:") {
		t.Fatalf("attach backlog %q does not contain prompt", string(msg.Payload))
	}
}

func TestIntegrationStoppedSessionCanRestartSameName(t *testing.T) {
	setTempCacheHome(t)

	name := uniqueTestSessionName("restart-int")
	td1 := startTestDaemon(t, name, []string{"/bin/sh", "-c", "printf 'first-run\\n'; sleep 0.2"}, true)
	waitForDaemonExit(t, td1.errCh)

	if running, err := SessionRunning(td1.paths, td1.name); err != nil {
		t.Fatalf("SessionRunning first run: %v", err)
	} else if running {
		t.Fatal("first run still reported running")
	}

	td2 := startTestDaemon(t, name, []string{"/bin/sh", "-c", "printf 'second-run\\n'; sleep 0.2"}, true)
	waitForDaemonExit(t, td2.errCh)

	record, err := os.ReadFile(td2.paths.RecordPath)
	if err != nil {
		t.Fatalf("ReadFile record: %v", err)
	}
	got := string(record)
	if !strings.Contains(got, "first-run") || !strings.Contains(got, "second-run") {
		t.Fatalf("record %q missing expected runs", got)
	}
}

func TestIntegrationSecondLiveDaemonDoesNotClobberSession(t *testing.T) {
	setTempCacheHome(t)

	name := uniqueTestSessionName("duplicate-live-int")
	td := startTestDaemon(t, name, []string{"/bin/sh"}, true)
	defer td.stop(t)

	secondErrCh := make(chan error, 1)
	go func() {
		secondErrCh <- RunDaemon(Config{
			Name:     name,
			Command:  []string{"/bin/sh"},
			NoPrompt: true,
			Record:   true,
		})
	}()

	select {
	case err := <-secondErrCh:
		if err == nil {
			t.Fatal("second RunDaemon succeeded, want running-session error")
		}
		if !strings.Contains(err.Error(), "already exists and is running") {
			t.Fatalf("second RunDaemon error = %v, want running-session error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for second RunDaemon to fail")
	}

	state, err := QueryStatus(td.paths, td.name)
	if err != nil {
		t.Fatalf("QueryStatus after second RunDaemon: %v", err)
	}
	if !state.Running {
		t.Fatal("original session no longer running after second RunDaemon")
	}
	if err := WaitForControlSocket(td.paths.SocketPath, time.Time{}, time.Second); err != nil {
		t.Fatalf("control socket no longer reachable after second RunDaemon: %v", err)
	}
}

func TestIntegrationNonReadingViewerDoesNotStallController(t *testing.T) {
	setTempCacheHome(t)

	td := startTestDaemon(t, uniqueTestSessionName("slow-viewer-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()
	c2 := attachTestClient(t, td.paths, td.name, "c2", false, false)
	defer c2.close()

	waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.ControllerClientID == "c1" && len(state.Clients) == 2
	})

	donePath := filepath.Join(tempDir(t), "controller-done.txt")
	cmd := "i=0; while [ $i -lt 4000 ]; do printf 'viewer-backpressure-line-%04d\\n' \"$i\"; i=$((i+1)); done; printf 'done\\n' > " + shellQuote(donePath) + "\n"
	if err := c1.sendInput(cmd); err != nil {
		t.Fatalf("sendInput output burst: %v", err)
	}

	waitForFileContains(t, donePath, "done")
	waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.ControllerClientID == "c1"
	})

	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenShowsCurrentPrompt(t *testing.T) {
	setTempCacheHome(t)

	command := []string{"/bin/sh", "-c", "printf 'Enter token: '; IFS= read -r token; printf 'got:%s\\n' \"$token\"; sleep 5"}
	td := startTestDaemon(t, uniqueTestSessionName("screen-int"), command, true)
	defer td.stop(t)

	waitForFileContains(t, td.paths.RecordPath, "Enter token: ")

	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshot, err := QueryScreen(td.paths, td.name)
		if err == nil && strings.Contains(snapshot.Text, "Enter token:") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for prompt in screen snapshot")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestIntegrationResizeUpdatesPTYScreenAndMetadata(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "python3")

	sizePath := filepath.Join(tempDir(t), "resize-size.txt")
	donePath := filepath.Join(tempDir(t), "resize-done.txt")
	td := startTestDaemon(t, uniqueTestSessionName("resize-shell-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.ControllerClientID == "c1"
	})

	if err := c1.sendResize(41, 101); err != nil {
		t.Fatalf("sendResize: %v", err)
	}

	status := waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.Rows == 41 && state.Cols == 101
	})
	if status.Rows != 41 || status.Cols != 101 {
		t.Fatalf("status size = %dx%d, want 41x101", status.Rows, status.Cols)
	}

	screen := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 41 && snapshot.Cols == 101
	})
	if screen.Rows != 41 || screen.Cols != 101 {
		t.Fatalf("screen size = %dx%d, want 41x101", screen.Rows, screen.Cols)
	}

	pythonCmd := "python3 -c 'import fcntl, struct, termios; rows, cols, _, _ = struct.unpack(\"HHHH\", fcntl.ioctl(0, termios.TIOCGWINSZ, struct.pack(\"HHHH\", 0, 0, 0, 0))); print(f\"{rows} {cols}\")' > " + shellQuote(sizePath)
	if err := c1.sendInput("sh -c " + shellQuote(pythonCmd+"; printf ok > "+shellQuote(donePath)) + "\n"); err != nil {
		t.Fatalf("sendInput child ioctl size: %v", err)
	}
	waitForFileContains(t, donePath, "ok")
	sizeData, err := os.ReadFile(sizePath)
	if err != nil {
		t.Fatalf("ReadFile sizePath: %v", err)
	}
	gotSize := strings.TrimSpace(string(sizeData))
	if gotSize != "41 101" {
		t.Fatalf("child stty size = %q, want %q", gotSize, "41 101")
	}

	meta, err := ReadMetadata(td.paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.Rows != 41 || meta.Cols != 101 {
		t.Fatalf("metadata size = %dx%d, want 41x101", meta.Rows, meta.Cols)
	}
}

func TestIntegrationStartupSizeSeedsPTYAndScreen(t *testing.T) {
	setTempCacheHome(t)

	sizePath := filepath.Join(tempDir(t), "stty-size.txt")
	td := startSizedTestDaemon(t, uniqueTestSessionName("startup-size-int"), []string{"/bin/sh", "-c", "stty size > " + shellQuote(sizePath) + "; sleep 5"}, true, 37, 111)
	defer td.stop(t)

	waitForFileContains(t, sizePath, "37 111")
	snapshot := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 37 && snapshot.Cols == 111
	})
	if snapshot.Rows != 37 || snapshot.Cols != 111 {
		t.Fatalf("snapshot size = %dx%d, want 37x111", snapshot.Rows, snapshot.Cols)
	}
	meta, err := ReadMetadata(td.paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.Rows != 37 || meta.Cols != 111 {
		t.Fatalf("metadata size = %dx%d, want 37x111", meta.Rows, meta.Cols)
	}
}

func TestIntegrationTerminalQueriesDoNotLeakToClients(t *testing.T) {
	setTempCacheHome(t)

	td := startTestDaemon(t, uniqueTestSessionName("query-filter-int"), []string{"/bin/sh"}, true)
	defer td.stop(t)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	if err := c1.sendInput("printf '\\033[6n\\033[>c\\033]10;?\\a\\033]11;?\\a'\n"); err != nil {
		t.Fatalf("sendInput query burst: %v", err)
	}

	time.Sleep(300 * time.Millisecond)
	for _, needle := range []string{"\x1b[>c", "\x1b]10;?\a", "\x1b]11;?\a", "\x1b[6n"} {
		if c1.outputContains(needle) {
			t.Fatalf("client output leaked terminal query %q", needle)
		}
	}
}

// With a client attached the cursor query is still answered by the daemon's
// screen model, and exactly once: the client's terminal never sees it.
func TestIntegrationCursorPositionQueryIsAnsweredWithAttachedClient(t *testing.T) {
	setTempCacheHome(t)

	replyPath := filepath.Join(tempDir(t), "cursor-query-attached.reply")
	// The child waits for the client to attach: the point of the test is that a
	// query arriving while somebody watches is still answered centrally, not
	// how a pre-attach screen snapshot looks.
	command := []string{
		"/bin/sh",
		"-c",
		"oldstty=$(stty -g); " +
			"stty -icanon -echo min 1 time 0; " +
			"sleep 0.4; " +
			"printf '\\033[6n'; " +
			"dd bs=1 count=6 of=" + shellQuote(replyPath) + " 2>/dev/null; " +
			"stty \"$oldstty\"; " +
			"sleep 5",
	}
	td := startTestDaemon(t, uniqueTestSessionName("query-cpr-attached"), command, true)
	defer td.stop(t)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	waitForFileContains(t, replyPath, "\x1b[")
	reply, err := os.ReadFile(replyPath)
	if err != nil {
		t.Fatalf("ReadFile reply: %v", err)
	}
	if got := string(reply); got != "\x1b[1;1R" {
		t.Fatalf("cursor position reply = %q, want %q", got, "\x1b[1;1R")
	}
	if c1.outputContains("\x1b[6n") {
		t.Fatalf("client saw the cursor query; it must be answered centrally")
	}
}

func TestIntegrationCursorPositionQueryIsAnsweredWithoutAttachedClients(t *testing.T) {
	setTempCacheHome(t)

	replyPath := filepath.Join(tempDir(t), "cursor-query.reply")
	command := []string{
		"/bin/sh",
		"-c",
		"oldstty=$(stty -g); " +
			"stty -icanon -echo min 1 time 0; " +
			"printf '\\033[6n'; " +
			"dd bs=1 count=6 of=" + shellQuote(replyPath) + " 2>/dev/null; " +
			"stty \"$oldstty\"; " +
			"sleep 5",
	}
	td := startTestDaemon(t, uniqueTestSessionName("query-cpr-int"), command, true)
	defer td.stop(t)

	waitForFileContains(t, replyPath, "\x1b[")
	reply, err := os.ReadFile(replyPath)
	if err != nil {
		t.Fatalf("ReadFile reply: %v", err)
	}
	if got := string(reply); got != "\x1b[1;1R" {
		t.Fatalf("cursor position reply = %q, want %q", got, "\x1b[1;1R")
	}
}

func TestIntegrationDAAndColorQueriesAreAnsweredWithoutAttachedClients(t *testing.T) {
	setTempCacheHome(t)

	replyPath := filepath.Join(tempDir(t), "terminal-queries.reply")
	command := []string{
		"/bin/sh",
		"-c",
		"oldstty=$(stty -g); " +
			"stty -icanon -echo min 0 time 5; " +
			"printf '\\033[>c\\033]10;?\\a\\033]11;?\\a'; " +
			"dd bs=1 count=96 of=" + shellQuote(replyPath) + " 2>/dev/null || true; " +
			"stty \"$oldstty\"; " +
			"sleep 5",
	}
	td := startTestDaemon(t, uniqueTestSessionName("query-da-osc-int"), command, true)
	defer td.stop(t)

	waitForFileContains(t, replyPath, defaultDA2Response)
	waitForFileContains(t, replyPath, defaultForegroundReply)
	waitForFileContains(t, replyPath, defaultBackgroundReply)

	reply, err := os.ReadFile(replyPath)
	if err != nil {
		t.Fatalf("ReadFile reply: %v", err)
	}
	got := string(reply)
	for _, want := range []string{defaultDA2Response, defaultForegroundReply, defaultBackgroundReply} {
		if !strings.Contains(got, want) {
			t.Fatalf("reply %q missing %q", got, want)
		}
	}
}

func TestIntegrationQueryScreenTracksUnattendedBusyboxVi(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vi")

	filePath := filepath.Join(tempDir(t), "busybox-vi-unattended.txt")
	content := "alpha\nbeta\ngamma\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	td := startTestDaemon(t, uniqueTestSessionName("vi-unattended-int"), []string{"/bin/sh", "-c", "vi " + shellQuote(filePath)}, true)
	defer td.stop(t)

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Alternate &&
			strings.Contains(snapshot.Text, "alpha") &&
			strings.Contains(snapshot.Text, "gamma")
	})
}

func TestIntegrationQueryScreenTracksUnattendedVim(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	filePath := filepath.Join(tempDir(t), "vim-unattended.txt")
	content := "vim unattended\nsecond line\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	td := startTestDaemon(t, uniqueTestSessionName("vim-unattended-int"), []string{"/bin/sh", "-c", "vim -Nu NONE -n " + shellQuote(filePath)}, true)
	defer td.stop(t)

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Alternate &&
			(strings.Contains(snapshot.Text, "vim unattended") || strings.Contains(snapshot.Text, filepath.Base(filePath)))
	})
}

func TestIntegrationQueryScreenTracksAlternateScreen(t *testing.T) {
	setTempCacheHome(t)

	command := []string{"/bin/sh", "-c", "printf 'main screen\\n'; sleep 0.2; printf '\\033[?1049h\\033[2J\\033[Halt view'; sleep 5"}
	td := startTestDaemon(t, uniqueTestSessionName("alt-screen-int"), command, true)
	defer td.stop(t)

	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshot, err := QueryScreen(td.paths, td.name)
		if err == nil && snapshot.Alternate && strings.Contains(snapshot.Text, "alt view") && !strings.Contains(snapshot.Text, "main screen") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for alternate-screen snapshot")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestIntegrationQueryScreenRestoresPrimaryAfterAlternateExit(t *testing.T) {
	setTempCacheHome(t)

	command := []string{"/bin/sh", "-c", "printf 'main screen\\n'; sleep 0.2; printf '\\033[?1049h\\033[2J\\033[Halt view'; sleep 0.2; printf '\\033[?1049l'; sleep 5"}
	td := startTestDaemon(t, uniqueTestSessionName("alt-restore-int"), command, true)
	defer td.stop(t)

	deadline := time.Now().Add(5 * time.Second)
	for {
		snapshot, err := QueryScreen(td.paths, td.name)
		if err == nil && !snapshot.Alternate && strings.Contains(snapshot.Text, "main screen") && !strings.Contains(snapshot.Text, "alt view") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for primary screen restore")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// Attaching to a session in the alternate screen has to put the viewer's
// terminal there too; otherwise the child's later 1049l wipes the human's shell.
func TestIntegrationAttachPayloadCarriesTheAlternateScreen(t *testing.T) {
	setTempCacheHome(t)

	command := []string{"/bin/sh", "-c", "printf '\\033[?1049h\\033[2J\\033[Halt view'; sleep 5"}
	td := startTestDaemon(t, uniqueTestSessionName("attach-alt-int"), command, true)
	defer td.stop(t)

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Alternate && strings.Contains(snapshot.Text, "alt view")
	})

	payload := attachPayload(t, td.paths, td.name, "viewer")
	if !bytes.HasPrefix(payload, []byte("\x1b[?1049h")) {
		t.Fatalf("attach payload does not enter the alternate screen: %q", payload)
	}
	if !strings.Contains(string(payload), "alt view") {
		t.Fatalf("attach payload lost the screen text: %q", payload)
	}
}

func TestIntegrationAttachPayloadLeavesTheAlternateScreenForANormalSession(t *testing.T) {
	setTempCacheHome(t)

	command := []string{"/bin/sh", "-c", "printf 'hallo\\n'; sleep 5"}
	td := startTestDaemon(t, uniqueTestSessionName("attach-normal-int"), command, true)
	defer td.stop(t)

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return !snapshot.Alternate && strings.Contains(snapshot.Text, "hallo")
	})

	payload := attachPayload(t, td.paths, td.name, "viewer")
	if !bytes.HasPrefix(payload, []byte("\x1b[?1049l")) {
		t.Fatalf("attach payload does not leave the alternate screen: %q", payload)
	}
	if bytes.Contains(payload, []byte("\x1b[?1049h")) {
		t.Fatalf("attach payload enters the alternate screen for a normal session: %q", payload)
	}
}

func TestIntegrationAttachPayloadCarriesColours(t *testing.T) {
	setTempCacheHome(t)

	command := []string{"/bin/sh", "-c", "printf '\\033[31mrot\\033[0m und \\033[1;44mblau\\033[0m\\n'; sleep 5"}
	td := startTestDaemon(t, uniqueTestSessionName("attach-color-int"), command, true)
	defer td.stop(t)

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "rot und blau")
	})

	payload := attachPayload(t, td.paths, td.name, "viewer")
	for _, want := range []string{"\x1b[38;2;", "\x1b[48;2;", "rot", "blau"} {
		if !bytes.Contains(payload, []byte(want)) {
			t.Fatalf("attach payload lacks %q: %q", want, payload)
		}
	}
}

// attachPayload attaches a plain viewer and returns the first output message,
// which is the repaint the viewer's terminal would draw.
func attachPayload(t *testing.T, paths Paths, sessionName, clientID string) []byte {
	t.Helper()
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		t.Fatalf("DialControl: %v", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("SetDeadline: %v", err)
	}
	if err := SendJSON(conn, protocol.AttachRequest{
		Type:        protocol.MessageAttachReq,
		Session:     sessionName,
		ClientID:    clientID,
		WantControl: false,
		Size:        protocol.Size{Rows: 24, Cols: 80},
	}); err != nil {
		t.Fatalf("SendJSON attach: %v", err)
	}
	resp, err := ReadJSON[protocol.AttachResponse](conn)
	if err != nil {
		t.Fatalf("ReadJSON attach response: %v", err)
	}
	if !resp.OK {
		t.Fatalf("attach response not ok: %+v", resp)
	}
	msg, err := ReadJSON[protocol.OutputMessage](conn)
	if err != nil {
		t.Fatalf("ReadJSON output message: %v", err)
	}
	return msg.Payload
}

func TestIntegrationQueryScreenTracksLess(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "less")

	td := startTestDaemon(t, uniqueTestSessionName("less-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "less-screen.txt")
	donePath := filepath.Join(tempDir(t), "less-done.txt")
	content := "less line one\nless line two\nless line three\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("less " + shellQuote(filePath) + "; printf 'after-less\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput less: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "less line one") &&
			strings.Contains(snapshot.Text, "less line three")
	})

	if err := c1.sendInput("q"); err != nil {
		t.Fatalf("sendInput less quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-less")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenTracksVimStartupAndQuit(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-screen.txt")
	donePath := filepath.Join(tempDir(t), "vim-done.txt")
	content := "vim screen probe\nsecond line\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Alternate &&
			(strings.Contains(snapshot.Text, "vim screen probe") || strings.Contains(snapshot.Text, filepath.Base(filePath)))
	})

	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenTracksVimCursorMovement(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-cursor-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-cursor.txt")
	donePath := filepath.Join(tempDir(t), "vim-cursor-done.txt")
	content := "first line\nsecond line\nthird line\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim-cursor\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	initial := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "first line") && strings.Contains(snapshot.Text, "third line")
	})

	if err := c1.sendInput("jll"); err != nil {
		t.Fatalf("sendInput vim cursor motion: %v", err)
	}

	moved := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.CursorRow > initial.CursorRow || snapshot.CursorCol > initial.CursorCol
	})
	if moved.CursorRow <= initial.CursorRow {
		t.Fatalf("cursor row did not advance: initial=%d moved=%d", initial.CursorRow, moved.CursorRow)
	}
	if moved.CursorCol <= initial.CursorCol {
		t.Fatalf("cursor col did not advance: initial=%d moved=%d", initial.CursorCol, moved.CursorCol)
	}

	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim-cursor")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenTracksVimCommandLinePrompt(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-cmdline-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-cmdline.txt")
	donePath := filepath.Join(tempDir(t), "vim-cmdline-done.txt")
	content := "alpha\nbeta\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim-cmdline\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "alpha") && strings.Contains(snapshot.Text, "beta")
	})

	if err := c1.sendInput(":set nu"); err != nil {
		t.Fatalf("sendInput vim cmdline: %v", err)
	}

	prompt := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Alternate && strings.Contains(snapshot.Text, ":set nu")
	})
	if prompt.CursorRow < prompt.Rows-1 {
		t.Fatalf("expected command prompt near bottom row, got cursor row %d of %d", prompt.CursorRow, prompt.Rows)
	}

	if err := c1.sendInput("\x1b"); err != nil {
		t.Fatalf("sendInput vim cmdline escape: %v", err)
	}
	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim-cmdline")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenTracksVimCommandLinePromptAfterLiveResize(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-resize-cmdline-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-resize-cmdline.txt")
	donePath := filepath.Join(tempDir(t), "vim-resize-cmdline-done.txt")
	content := "alpha\nbeta\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim-resize-cmdline\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "alpha") && strings.Contains(snapshot.Text, "beta")
	})

	if err := c1.sendResize(17, 72); err != nil {
		t.Fatalf("sendResize: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 17 && snapshot.Cols == 72 &&
			snapshot.Alternate && strings.Contains(snapshot.Text, "alpha")
	})

	if err := c1.sendInput(":set nu"); err != nil {
		t.Fatalf("sendInput vim cmdline: %v", err)
	}

	prompt := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 17 && snapshot.Cols == 72 &&
			snapshot.Alternate && strings.Contains(snapshot.Text, ":set nu")
	})
	if prompt.CursorRow < prompt.Rows-1 {
		t.Fatalf("expected command prompt near bottom row after resize, got cursor row %d of %d", prompt.CursorRow, prompt.Rows)
	}

	if err := c1.sendInput("\x1b"); err != nil {
		t.Fatalf("sendInput vim cmdline escape: %v", err)
	}
	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim-resize-cmdline")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenClearsVimCommandLinePromptOnEscape(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-cmdline-clear-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-cmdline-clear.txt")
	donePath := filepath.Join(tempDir(t), "vim-cmdline-clear-done.txt")
	content := "alpha\nbeta\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim-cmdline-clear\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "alpha") && strings.Contains(snapshot.Text, "beta")
	})

	if err := c1.sendInput(":set nu"); err != nil {
		t.Fatalf("sendInput vim cmdline: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, ":set nu")
	})

	if err := c1.sendInput("\x1b"); err != nil {
		t.Fatalf("sendInput vim cmdline escape: %v", err)
	}

	cleared := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return !strings.Contains(snapshot.Text, ":set nu")
	})
	if strings.Contains(cleared.Text, ":set nu") {
		t.Fatalf("expected command-line prompt to clear, snapshot %q", cleared.Text)
	}

	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim-cmdline-clear")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenClearsVimCommandLinePromptAfterLiveResize(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-cmdline-clear-resize-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-cmdline-clear-resize.txt")
	donePath := filepath.Join(tempDir(t), "vim-cmdline-clear-resize-done.txt")
	content := "alpha\nbeta\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim-cmdline-clear-resize\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "alpha") && strings.Contains(snapshot.Text, "beta")
	})

	if err := c1.sendResize(17, 72); err != nil {
		t.Fatalf("sendResize: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 17 && snapshot.Cols == 72 &&
			snapshot.Alternate && strings.Contains(snapshot.Text, "alpha")
	})

	if err := c1.sendInput(":set nu"); err != nil {
		t.Fatalf("sendInput vim cmdline: %v", err)
	}

	prompt := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 17 && snapshot.Cols == 72 &&
			snapshot.Alternate && strings.Contains(snapshot.Text, ":set nu")
	})
	if prompt.CursorRow < prompt.Rows-1 {
		t.Fatalf("expected command prompt near bottom row after resize, got cursor row %d of %d", prompt.CursorRow, prompt.Rows)
	}

	if err := c1.sendInput("\x1b"); err != nil {
		t.Fatalf("sendInput vim cmdline escape: %v", err)
	}

	cleared := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 17 && snapshot.Cols == 72 &&
			!strings.Contains(snapshot.Text, ":set nu") &&
			strings.Contains(snapshot.Text, "alpha")
	})
	if strings.Contains(cleared.Text, ":set nu") {
		t.Fatalf("expected resized command-line prompt to clear, snapshot %q", cleared.Text)
	}

	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim-cmdline-clear-resize")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenTracksVimInsertModeRedraw(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-insert-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-insert.txt")
	donePath := filepath.Join(tempDir(t), "vim-insert-done.txt")
	content := "alpha\nbeta\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim-insert\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "alpha") && strings.Contains(snapshot.Text, "beta")
	})

	if err := c1.sendInput("Goinserted through remu"); err != nil {
		t.Fatalf("sendInput vim insert text: %v", err)
	}

	insertSnapshot := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "inserted through remu")
	})
	if !strings.Contains(insertSnapshot.Text, "-- INSERT --") {
		t.Fatalf("expected insert mode indicator in snapshot %q", insertSnapshot.Text)
	}

	if err := c1.sendInput("\x1b"); err != nil {
		t.Fatalf("sendInput vim escape: %v", err)
	}

	normalSnapshot := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "inserted through remu") && !strings.Contains(snapshot.Text, "-- INSERT --")
	})
	if normalSnapshot.CursorRow < 2 {
		t.Fatalf("unexpected cursor row after leaving insert mode: %d", normalSnapshot.CursorRow)
	}

	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim-insert")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenTracksVimSearchPromptAndJump(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-search-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-search.txt")
	donePath := filepath.Join(tempDir(t), "vim-search-done.txt")
	content := "alpha\nbeta target\ncharlie\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim-search\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "alpha") && strings.Contains(snapshot.Text, "beta target")
	})

	if err := c1.sendInput("/target"); err != nil {
		t.Fatalf("sendInput vim search prompt: %v", err)
	}

	promptSnapshot := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Alternate && strings.Contains(snapshot.Text, "/target")
	})
	if promptSnapshot.CursorRow < promptSnapshot.Rows-1 {
		t.Fatalf("expected search prompt near bottom row, got cursor row %d of %d", promptSnapshot.CursorRow, promptSnapshot.Rows)
	}

	if err := c1.sendInput("\r"); err != nil {
		t.Fatalf("sendInput vim search enter: %v", err)
	}

	jumpSnapshot := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.CursorRow == 2
	})
	if !strings.Contains(jumpSnapshot.Text, "beta target") {
		t.Fatalf("expected target line visible after search, snapshot %q", jumpSnapshot.Text)
	}
	if jumpSnapshot.CursorCol < 2 {
		t.Fatalf("expected cursor to move into the matched line, got col %d", jumpSnapshot.CursorCol)
	}

	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim-search")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenClearsVimSearchPromptOnEscape(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-search-clear-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-search-clear.txt")
	donePath := filepath.Join(tempDir(t), "vim-search-clear-done.txt")
	content := "alpha\nbeta target\ncharlie\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim-search-clear\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "alpha") && strings.Contains(snapshot.Text, "beta target")
	})

	if err := c1.sendInput("/target"); err != nil {
		t.Fatalf("sendInput vim search prompt: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "/target")
	})

	if err := c1.sendInput("\x1b"); err != nil {
		t.Fatalf("sendInput vim search escape: %v", err)
	}

	cleared := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return !strings.Contains(snapshot.Text, "/target")
	})
	if strings.Contains(cleared.Text, "/target") {
		t.Fatalf("expected search prompt to clear, snapshot %q", cleared.Text)
	}

	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim-search-clear")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenClearsVimSearchPromptAfterLiveResize(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vim")

	td := startTestDaemon(t, uniqueTestSessionName("vim-search-clear-resize-int"), []string{"/bin/sh"}, true)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vim-search-clear-resize.txt")
	donePath := filepath.Join(tempDir(t), "vim-search-clear-resize-done.txt")
	content := "alpha\nbeta target\ncharlie\n"
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vim -Nu NONE -n " + shellQuote(filePath) + "; printf 'after-vim-search-clear-resize\\n' > " + shellQuote(donePath) + "\n"); err != nil {
		t.Fatalf("sendInput vim: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "alpha") && strings.Contains(snapshot.Text, "beta target")
	})

	if err := c1.sendResize(17, 72); err != nil {
		t.Fatalf("sendResize: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 17 && snapshot.Cols == 72 &&
			snapshot.Alternate && strings.Contains(snapshot.Text, "alpha")
	})

	if err := c1.sendInput("/target"); err != nil {
		t.Fatalf("sendInput vim search prompt: %v", err)
	}

	prompt := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 17 && snapshot.Cols == 72 &&
			snapshot.Alternate && strings.Contains(snapshot.Text, "/target")
	})
	if prompt.CursorRow < prompt.Rows-1 {
		t.Fatalf("expected search prompt near bottom row after resize, got cursor row %d of %d", prompt.CursorRow, prompt.Rows)
	}

	if err := c1.sendInput("\x1b"); err != nil {
		t.Fatalf("sendInput vim search escape: %v", err)
	}

	cleared := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return snapshot.Rows == 17 && snapshot.Cols == 72 &&
			!strings.Contains(snapshot.Text, "/target") &&
			strings.Contains(snapshot.Text, "beta target")
	})
	if strings.Contains(cleared.Text, "/target") {
		t.Fatalf("expected resized search prompt to clear, snapshot %q", cleared.Text)
	}

	if err := c1.sendInput(":q!\r"); err != nil {
		t.Fatalf("sendInput vim quit: %v", err)
	}
	waitForFileContains(t, donePath, "after-vim-search-clear-resize")
	if err := c1.sendInput("exit\n"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	waitForDaemonExit(t, td.errCh)
}

func TestIntegrationQueryScreenTracksBusyboxViEditFlow(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "vi")

	td := startTestDaemon(t, uniqueTestSessionName("vi-edit-int"), []string{"/bin/sh"}, true)
	defer td.stop(t)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	filePath := filepath.Join(tempDir(t), "vi-edit.txt")
	initial := "alpha\nbeta\n"
	if err := os.WriteFile(filePath, []byte(initial), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if err := c1.sendInput("vi " + shellQuote(filePath) + "\n"); err != nil {
		t.Fatalf("sendInput vi: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "alpha") && strings.Contains(snapshot.Text, "beta")
	})

	if err := c1.sendInput("Goadded from remu"); err != nil {
		t.Fatalf("sendInput vi insert: %v", err)
	}

	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "added from remu")
	})

	if err := c1.sendInput("\x1b"); err != nil {
		t.Fatalf("sendInput vi escape: %v", err)
	}
	snapshot := waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "added from remu")
	})
	if snapshot.CursorRow < 2 {
		t.Fatalf("unexpected cursor row after vi edit: %d", snapshot.CursorRow)
	}
}

// shortTempRoot keeps the test cache root short enough for the Unix socket
// paths built under it. Test session sockets append
// "cache/remu/sessions/<name>/control.sock" to the root, and Unix socket
// paths are limited to roughly 107 bytes, so a deep TMPDIR would make every
// daemon start fail with a path-length error.
func shortTempRoot() string {
	const maxRootLen = 24
	if len(os.TempDir()) <= maxRootLen {
		return os.TempDir()
	}
	if info, err := os.Stat("/tmp"); err == nil && info.IsDir() {
		return "/tmp"
	}
	return os.TempDir()
}

// tempDir gives fixtures a short path for the same reason as shortTempRoot:
// the path is typed into the shared shell and would otherwise wrap across
// screen lines in TUI tests.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(shortTempRoot(), "psit-fx-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})
	return dir
}

func setTempCacheHome(t *testing.T) {
	t.Helper()
	base, err := os.MkdirTemp(shortTempRoot(), "psit-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(base)
	})
	cacheHome := filepath.Join(base, "cache")
	t.Setenv("XDG_CACHE_HOME", cacheHome)
}

func startTestDaemon(t *testing.T, name string, command []string, noPrompt bool) *testDaemon {
	return startSizedTestDaemon(t, name, command, noPrompt, 0, 0)
}

func startSizedTestDaemon(t *testing.T, name string, command []string, noPrompt bool, rows, cols int) *testDaemon {
	t.Helper()

	paths, err := ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(Config{
			Name:     name,
			Command:  command,
			NoPrompt: noPrompt,
			Rows:     rows,
			Cols:     cols,
			// Most tests here inspect the recording; the default (no file at
			// all) has its own test.
			Record: true,
		})
	}()

	if err := WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}

	return &testDaemon{
		name:  name,
		paths: paths,
		errCh: errCh,
	}
}

func (td *testDaemon) stop(t *testing.T) {
	t.Helper()

	meta, _ := ReadMetadata(td.paths.MetaPath)
	signal := func(sig syscall.Signal) {
		running, err := SessionRunning(td.paths, td.name)
		if err != nil || !running {
			return
		}
		// The daemon owns the child group: its own shutdown kills the whole
		// group. Signalling only the child leaves a sleeping grandchild holding
		// the PTY, and the daemon waits for a reader that never ends.
		if meta.DaemonPID > 0 && meta.DaemonPID != os.Getpid() {
			if err := syscall.Kill(meta.DaemonPID, sig); err != nil && err != syscall.ESRCH {
				t.Fatalf("Signal(%s) daemon %d: %v", sig.String(), meta.DaemonPID, err)
			}
			return
		}
		if meta.PID > 0 {
			if err := syscall.Kill(-meta.PID, sig); err != nil && err != syscall.ESRCH {
				proc, findErr := os.FindProcess(meta.PID)
				if findErr != nil {
					t.Fatalf("FindProcess: %v", findErr)
				}
				if err := proc.Signal(sig); err != nil && err != syscall.ESRCH {
					t.Fatalf("Signal(%s): %v", sig.String(), err)
				}
			}
		}
	}

	signal(syscall.SIGTERM)

	select {
	case err := <-td.errCh:
		if err != nil {
			t.Fatalf("RunDaemon: %v", err)
		}
		return
	case <-time.After(2 * time.Second):
	}

	signal(syscall.SIGKILL)

	select {
	case err := <-td.errCh:
		if err != nil {
			t.Fatalf("RunDaemon: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for daemon exit")
	}
}

func waitForDaemonExit(t *testing.T, errCh <-chan error) {
	t.Helper()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("RunDaemon: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for daemon exit")
	}
}

func attachTestClient(t *testing.T, paths Paths, sessionName, clientID string, wantControl, drain bool) *attachedTestClient {
	t.Helper()

	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		t.Fatalf("DialControl: %v", err)
	}
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("SetDeadline: %v", err)
	}
	if err := SendJSON(conn, protocol.AttachRequest{
		Type:        protocol.MessageAttachReq,
		Session:     sessionName,
		ClientID:    clientID,
		WantControl: wantControl,
		Force:       false,
		Size:        protocol.Size{Rows: 24, Cols: 80},
	}); err != nil {
		t.Fatalf("SendJSON attach: %v", err)
	}

	dec := json.NewDecoder(conn)
	var resp protocol.AttachResponse
	if err := dec.Decode(&resp); err != nil {
		t.Fatalf("decode attach response: %v", err)
	}
	if !resp.OK {
		t.Fatalf("attach failed: %+v", resp)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		t.Fatalf("clear deadline: %v", err)
	}

	client := &attachedTestClient{
		id:   clientID,
		conn: conn,
		dec:  dec,
	}
	if drain {
		go func() {
			for {
				var raw json.RawMessage
				if err := client.dec.Decode(&raw); err != nil {
					return
				}
				var env struct {
					Type protocol.MessageType `json:"type"`
				}
				if err := json.Unmarshal(raw, &env); err != nil {
					continue
				}
				if env.Type != protocol.MessageOutput {
					continue
				}
				var msg protocol.OutputMessage
				if err := json.Unmarshal(raw, &msg); err != nil {
					continue
				}
				client.outputMu.Lock()
				client.output = append(client.output, msg.Payload...)
				client.outputMu.Unlock()
			}
		}()
	}
	return client
}

func (c *attachedTestClient) close() {
	_ = c.conn.Close()
}

func (c *attachedTestClient) sendInput(payload string) error {
	return SendJSON(c.conn, protocol.InputMessage{
		Type:     protocol.MessageInput,
		ClientID: c.id,
		Payload:  []byte(payload),
	})
}

func (c *attachedTestClient) sendResize(rows, cols int) error {
	return SendJSON(c.conn, protocol.ResizeMessage{
		Type:     protocol.MessageResize,
		ClientID: c.id,
		Size: protocol.Size{
			Rows: rows,
			Cols: cols,
		},
	})
}

func (c *attachedTestClient) outputContains(needle string) bool {
	c.outputMu.Lock()
	defer c.outputMu.Unlock()
	return strings.Contains(string(c.output), needle)
}

func waitForStatus(t *testing.T, paths Paths, sessionName string, pred func(protocol.Status) bool) protocol.Status {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for {
		state, err := QueryStatus(paths, sessionName)
		if err == nil && pred(state) {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for session status for %s", sessionName)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func waitForScreen(t *testing.T, paths Paths, sessionName string, pred func(protocol.ScreenSnapshot) bool) protocol.ScreenSnapshot {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	var last protocol.ScreenSnapshot
	for {
		snapshot, err := QueryScreen(paths, sessionName)
		if err == nil {
			last = snapshot
			if pred(snapshot) {
				return snapshot
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for screen snapshot for %s; last alternate=%v cursor=%d,%d text=%q", sessionName, last.Alternate, last.CursorRow, last.CursorCol, last.Text)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func waitForFileContains(t *testing.T, path, needle string) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), needle) {
			return
		}
		if time.Now().After(deadline) {
			if err != nil {
				t.Fatalf("timed out waiting for %q in %s: %v", needle, path, err)
			}
			t.Fatalf("timed out waiting for %q in %s", needle, path)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func uniqueTestSessionName(prefix string) string {
	return prefix + "-" + strings.ReplaceAll(time.Now().Format("150405.000000000"), ".", "-")
}

func shellQuote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", "'\"'\"'") + "'"
}

func requireCommand(t *testing.T, name string) {
	t.Helper()
	if _, err := exec.LookPath(name); err != nil {
		t.Skipf("%s not installed: %v", name, err)
	}
}

// A child that asks for terminal identity, window size and a mode report gets
// all three answers from the daemon, and an attached client sees none of the
// questions.
func TestIntegrationExtendedTerminalQueriesAreAnsweredCentrally(t *testing.T) {
	setTempCacheHome(t)

	replyPath := filepath.Join(tempDir(t), "extended-queries.reply")
	command := []string{
		"/bin/sh",
		"-c",
		"oldstty=$(stty -g); " +
			"stty -icanon -echo min 0 time 5; " +
			"printf '\\033[c\\033[18t\\033[14t\\033[?2026$p'; " +
			"dd bs=1 count=200 of=" + shellQuote(replyPath) + " 2>/dev/null; " +
			"stty \"$oldstty\"; " +
			"sleep 5",
	}
	td := startTestDaemon(t, uniqueTestSessionName("extended-queries-int"), command, true)
	defer td.stop(t)

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	waitForFileContains(t, replyPath, "\x1b[?62;22c")
	reply, err := os.ReadFile(replyPath)
	if err != nil {
		t.Fatalf("ReadFile reply: %v", err)
	}
	for _, want := range []string{"\x1b[?62;22c", "\x1b[8;", "\x1b[4;", "2026;0$y"} {
		if !bytes.Contains(reply, []byte(want)) {
			t.Fatalf("reply %q lacks %q", reply, want)
		}
	}
	// Exactly one answer per question: a second one would confuse the reader.
	if got := bytes.Count(reply, []byte("\x1b[8;")); got != 1 {
		t.Fatalf("size answer appears %d times, want 1: %q", got, reply)
	}
	if got := bytes.Count(reply, []byte("\x1b[4;")); got != 1 {
		t.Fatalf("pixel answer appears %d times, want 1: %q", got, reply)
	}
	for _, query := range []string{"\x1b[c", "\x1b[18t", "\x1b[14t", "\x1b[?2026$p"} {
		if c1.outputContains(query) {
			t.Fatalf("client saw the query %q; it must be answered centrally", query)
		}
	}
}

// A cap must stop the recording without stopping the session: the screen keeps
// updating, the file stays at the limit, and the event file says where it ended.
func TestIntegrationRecordingStopsAtTheLimit(t *testing.T) {
	setTempCacheHome(t)

	const limit = 4096
	name := uniqueTestSessionName("record-cap-int")
	paths, err := ResolvePaths(name)
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	startedAt := time.Now()
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunDaemon(Config{
			Name:           name,
			Command:        []string{"/bin/sh", "-c", "i=0; while [ $i -lt 3000 ]; do echo zeile-$i; i=$((i+1)); done; sleep 3"},
			NoPrompt:       true,
			RecordMaxBytes: limit,
			Record:         true,
		})
	}()
	if err := WaitForControlSocket(paths.SocketPath, startedAt, 3*time.Second); err != nil {
		t.Fatalf("WaitForControlSocket: %v", err)
	}
	td := &testDaemon{name: name, paths: paths, errCh: errCh}

	// The last line proves that live output kept flowing after the cap.
	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "zeile-2999")
	})

	info, err := os.Stat(paths.RecordPath)
	if err != nil {
		t.Fatalf("Stat record: %v", err)
	}
	if info.Size() > limit {
		t.Fatalf("recording is %d bytes, cap was %d", info.Size(), limit)
	}

	events, err := os.ReadFile(paths.EventsPath)
	if err != nil {
		t.Fatalf("ReadFile events: %v", err)
	}
	if bytes.Count(events, []byte(`"record_cap"`)) != 1 {
		t.Fatalf("events must carry exactly one record_cap marker, got:\n%s", tailLines(events, 3))
	}

	// session.json is refreshed at most every 500 ms; the running status answers
	// from live state, so it is the right place for an exact size.
	deadline := time.Now().Add(2 * time.Second)
	var live int64
	for {
		status, statusErr := QueryStatus(paths, name)
		if statusErr == nil {
			live = status.BytesRecorded
			if live == limit || time.Now().After(deadline) {
				break
			}
		} else if time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if live != limit {
		t.Fatalf("live BytesRecorded %d, want %d", live, limit)
	}

	// Let the child end on its own: the daemon then writes the final metadata
	// and exits, which the throttled writer needs to reach the exact size.
	waitForDaemonExit(t, errCh)
	meta, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	if meta.BytesRecorded != limit {
		t.Fatalf("BytesRecorded %d after stop, want %d", meta.BytesRecorded, limit)
	}

	// The cap message goes through the daemon's own log writer, so it has to
	// land in daemon.log rather than on whatever stderr the daemon inherited.
	logData, err := os.ReadFile(filepath.Join(paths.SessionDir, "daemon.log"))
	if err != nil {
		t.Fatalf("read daemon log: %v", err)
	}
	if !strings.Contains(string(logData), "recording stopped at 4096 bytes") {
		t.Fatalf("daemon.log lacks the cap message: %q", logData)
	}
}

// tailLines keeps a failure message readable.
func tailLines(data []byte, n int) string {
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// Output events carry offset and length instead of the bytes themselves; the
// event file must stay small and a stopped session must still rebuild its
// screen from the raw stream alone.
func TestIntegrationOutputEventsPointIntoTheRecording(t *testing.T) {
	setTempCacheHome(t)

	td := startTestDaemon(t, uniqueTestSessionName("events-offset-int"), []string{"/bin/sh", "-c", "printf 'hallo welt\\n'; sleep 5"}, true)
	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "hallo welt")
	})
	td.stop(t)

	events, err := os.ReadFile(td.paths.EventsPath)
	if err != nil {
		t.Fatalf("ReadFile events: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(events)), "\n")
	outputs := 0
	for _, line := range lines {
		if !strings.Contains(line, `"type":"output"`) {
			continue
		}
		outputs++
		if !strings.Contains(line, `"offset"`) || !strings.Contains(line, `"length"`) {
			t.Fatalf("output event %q lacks offset/length", line)
		}
		if strings.Contains(line, `"payload"`) {
			t.Fatalf("output event %q still carries the bytes inline", line)
		}
	}
	if outputs == 0 {
		t.Fatal("no output events recorded; the test proves nothing")
	}

	snapshot, err := termstate.SnapshotFromEvents(td.paths.RecordPath, td.paths.EventsPath, 24, 80)
	if err != nil {
		t.Fatalf("SnapshotFromEvents: %v", err)
	}
	if !strings.Contains(snapshot.Text, "hallo welt") {
		t.Fatalf("rebuilt screen %q lacks the output", snapshot.Text)
	}
}

// Attach, input and detach run on different goroutines; the client map and the
// control state must only be touched under the lock, and a client that drops
// during its handshake must not stay behind as a ghost.
func TestIntegrationAttachInputAndDropDoNotRace(t *testing.T) {
	setTempCacheHome(t)
	td := startTestDaemon(t, uniqueTestSessionName("race-int"), []string{"/bin/sh", "-c", "sleep 30"}, true)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			conn, err := DialControl(td.paths.SocketPath)
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			_ = SendJSON(conn, protocol.AttachRequest{
				Type:        protocol.MessageAttachReq,
				Session:     td.name,
				ClientID:    fmt.Sprintf("client-%d", i),
				WantControl: i%2 == 0,
				Size:        protocol.Size{Rows: 24, Cols: 80},
			})
			_, _ = ReadJSON[protocol.AttachResponse](conn)
			_ = SendJSON(conn, protocol.InputMessage{
				Type:     protocol.MessageInput,
				ClientID: fmt.Sprintf("client-%d", i),
				Payload:  []byte("x"),
			})
			// Drop without a detach message, like a killed viewer.
			_ = conn.Close()
		}(i)
	}
	for i := 0; i < 20; i++ {
		_, _ = SendInput(td.paths, td.name, []byte("y"), true)
	}
	wg.Wait()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status, err := QueryStatus(td.paths, td.name)
		if err == nil && len(status.Clients) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	status, _ := QueryStatus(td.paths, td.name)
	t.Fatalf("clients left behind after their connections dropped: %+v", status.Clients)
}

// A viewer's size poll must not turn into a stream of resize events and SIGWINCH
// signals for a size that never changed.
func TestIntegrationIdenticalResizeIsNotRecordedTwice(t *testing.T) {
	setTempCacheHome(t)
	td := startTestDaemon(t, uniqueTestSessionName("resize-int"), []string{"/bin/sh", "-c", "sleep 30"}, true)

	conn, err := DialControl(td.paths.SocketPath)
	if err != nil {
		t.Fatalf("DialControl: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if err := SendJSON(conn, protocol.AttachRequest{
		Type:        protocol.MessageAttachReq,
		Session:     td.name,
		ClientID:    "controller",
		WantControl: true,
		Size:        protocol.Size{Rows: 24, Cols: 80},
	}); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if _, err := ReadJSON[protocol.AttachResponse](conn); err != nil {
		t.Fatalf("attach response: %v", err)
	}

	resize := func(rows, cols int) {
		if err := SendJSON(conn, protocol.ResizeMessage{
			Type:     protocol.MessageResize,
			ClientID: "controller",
			Size:     protocol.Size{Rows: rows, Cols: cols},
		}); err != nil {
			t.Fatalf("resize: %v", err)
		}
	}
	resize(30, 100)
	resize(30, 100)
	resize(30, 100)
	time.Sleep(300 * time.Millisecond)

	events, err := stream.ReadEvents(td.paths.EventsPath)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	resizes := 0
	for _, event := range events {
		if event.Type == stream.EventResize && event.Rows == 30 && event.Cols == 100 {
			resizes++
		}
	}
	if resizes != 1 {
		t.Fatalf("%d resize events for one size change, want 1", resizes)
	}
}
