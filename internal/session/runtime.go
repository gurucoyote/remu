package session

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/gurucoyote/remu/internal/control"
	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/stream"
	"github.com/gurucoyote/remu/internal/termstate"
)

type Config struct {
	Name     string
	Command  []string
	NoPrompt bool
	Rows     int
	Cols     int
	// Hold keeps the daemon alive after the child exits, so the last screen
	// stays readable and the session can still be attached and inspected.
	Hold bool
	// SocketPath puts the session at an explicit address instead of the cache
	// tree; the other session files sit next to the socket.
	SocketPath string
	// RecordMaxBytes caps one recording run; the session keeps running and
	// clients keep receiving output. Zero means no cap. The cap counts from the
	// run's start, so a restarted session whose file is already full records
	// again instead of stopping at the first byte.
	RecordMaxBytes int64
	// Record turns the durable recording on at start. It is off by default:
	// the stream holds everything typed, passwords included, and a shared
	// session is no place for a transcript nobody asked for.
	Record bool
	// HistoryLines is how many lines scrolled off the top the screen model
	// keeps for reading. Zero keeps none; the CLI resolves REMU_HISTORY and
	// passes the value, so the default lives where the user can see it.
	HistoryLines int
}

type clientConn struct {
	id     string
	conn   net.Conn
	enc    *json.Encoder
	sendCh chan any
	done   chan struct{}
	once   sync.Once
}

type runtime struct {
	paths    Paths
	config   Config
	ln       net.Listener
	ptmx     *os.File
	record   *os.File
	events   *os.File
	eventsMu sync.Mutex
	cmd      *exec.Cmd
	mu       sync.Mutex
	state    control.SessionState
	clients  map[string]*clientConn
	recordCh chan []byte
	// recordLimit caps the recording; recordCapped says the cap was hit and is
	// read by the PTY loop so no further output events are written either.
	recordLimit  int64
	recordCapped bool
	// recordQueued is the offset the next recorded chunk will get. It is only
	// touched under rt.mu, because record on/off changes it from a control
	// goroutine while the PTY reader appends.
	recordQueued int64
	// recordGap counts bytes that arrived while recording was off, so the event
	// written on the next "on" tells a replay how much it never saw.
	recordGap  int64
	recordDone chan struct{}
	term       *termstate.Model
	queries    terminalQueryResponder
	// logFile is the daemon's own log writer, rotated by size. Nil means the
	// session dir is not writable and the daemon logs to stderr instead.
	logFile *daemonLog
}

const attachBacklogBytes int64 = 16 * 1024
const clientSendQueueSize = 64
const recordQueueSize = 64
const defaultTerm = "xterm-256color"

func RunDaemon(cfg Config) error {
	paths, err := ResolvePathsWith(cfg.Name, cfg.SocketPath)
	if err != nil {
		return err
	}
	if err := EnsureDir(paths.SessionDir); err != nil {
		return err
	}

	rows, cols := normalizeStartupSize(cfg.Rows, cfg.Cols)

	rt := &runtime{
		paths:       paths,
		config:      cfg,
		state:       control.NewSessionState(cfg.Name),
		clients:     map[string]*clientConn{},
		recordCh:    make(chan []byte, recordQueueSize),
		recordDone:  make(chan struct{}),
		term:        termstate.NewWithHistory(rows, cols, cfg.HistoryLines),
		recordLimit: cfg.RecordMaxBytes,
	}
	// The state carries the switch the PTY reader and status read; the file
	// itself is opened in startCommand only when this is true.
	rt.state.Recording = cfg.Record

	if err := rt.ensureSocketAvailable(); err != nil {
		return err
	}
	// The daemon logs through its own writer, not through the descriptor the
	// parent opened, so it can rotate a long-lived log while running. A failure
	// here is not fatal: the session keeps running and the lines go to stderr.
	if logFile, err := openDaemonLog(filepath.Join(paths.SessionDir, "daemon.log"), daemonLogMaxBytes); err == nil {
		rt.logFile = logFile
	}
	if err := rt.startCommand(); err != nil {
		return err
	}
	defer rt.cleanup()
	// The initial metadata carries the real size, so a restart never reports
	// fewer bytes than the file holds.
	rt.mu.Lock()
	initial := rt.metadataLocked()
	rt.mu.Unlock()
	if err := WriteMetadata(rt.paths.MetaPath, initial); err != nil {
		return err
	}

	// A held session outlives its child, so the daemon needs its own way out:
	// on SIGTERM/SIGINT it marks the session stopped, removes the socket and
	// lets serve return, instead of dying and leaving a socket behind.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	go func() {
		<-ctx.Done()
		rt.shutdown()
	}()

	// A failure before the listener exists (a socket path over the limit, a
	// missing permission) must not leave the child running: cleanup waits for
	// recordDone, which only ends when the PTY reader does.
	if err := rt.serve(); err != nil {
		rt.shutdown()
		return err
	}
	// A child that ended before the listener was up leaves serve without an
	// error. Marking the session stopped here keeps the metadata honest even
	// when waitChild had no chance to write it.
	rt.shutdown()
	return nil
}

// shutdown ends the daemon from the outside: running false, socket removed,
// PTY closed so a still running child gets its hangup.
func (rt *runtime) shutdown() {
	rt.mu.Lock()
	rt.state.Running = false
	// Nothing is recorded after this point; the file stays where it is.
	rt.state.Recording = false
	meta := rt.metadataLocked()
	ln := rt.ln
	ptmx := rt.ptmx
	rt.mu.Unlock()

	_ = WriteMetadata(rt.paths.MetaPath, meta)
	if ln != nil {
		_ = ln.Close()
	}
	_ = os.Remove(rt.paths.SocketPath)
	// The daemon is going away, so the child goes with it: a session nobody can
	// reach is worse than an ended one. Closing the PTY alone is not enough -
	// the reader stays in its syscall while the child still holds the slave
	// side, and cleanup would wait forever.
	if rt.cmd != nil && rt.cmd.Process != nil {
		// pty.Start puts the child in its own session, so the group kill
		// covers grandchildren. macOS does not always deliver it, and a child
		// that survives keeps the PTY open, which would hang cleanup.
		if err := syscall.Kill(-rt.cmd.Process.Pid, syscall.SIGKILL); err != nil {
			_ = rt.cmd.Process.Kill()
		}
	}
	if ptmx != nil {
		_ = ptmx.Close()
	}
}

// openRecording opens the raw stream and the event file for appending. It is
// the one place that makes a session recordable: start uses it when --record
// was given, and record on uses it when a session started without it.
func (rt *runtime) openRecording() error {
	record, err := os.OpenFile(rt.paths.RecordPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open record file: %w", err)
	}
	info, statErr := record.Stat()
	events, err := stream.OpenEventFile(rt.paths.EventsPath)
	if err != nil {
		_ = record.Close()
		return fmt.Errorf("open event file: %w", err)
	}
	size := int64(0)
	if statErr == nil {
		size = info.Size()
	}
	rt.mu.Lock()
	rt.record = record
	rt.events = events
	rt.recordQueued = size
	rt.recordCapped = false
	rt.state.BytesRecorded = size
	// The cap counts from this run, not from the file's beginning: a restarted
	// session whose file is already full must record again instead of stopping
	// at the first byte.
	if max := rt.config.RecordMaxBytes; max > 0 {
		rt.recordLimit = size + max
	} else {
		rt.recordLimit = 0
	}
	rt.mu.Unlock()
	return nil
}

// setRecording is the runtime switch behind "remu record on|off". Turning it
// off keeps the file handle and the live session untouched; only durable bytes
// stop. Turning it on after a gap writes an event with the number of bytes that
// were never recorded, so a replay cannot pretend the time was empty.
func (rt *runtime) setRecording(on bool) error {
	rt.mu.Lock()
	current := rt.state.Recording
	needsOpen := on && rt.record == nil
	rt.mu.Unlock()
	if current == on {
		return nil
	}
	if needsOpen {
		if err := rt.openRecording(); err != nil {
			return err
		}
	}

	rt.mu.Lock()
	gap := rt.recordGap
	rt.recordGap = 0
	rt.state.Recording = on
	if on {
		rt.recordCapped = false
	}
	rt.mu.Unlock()

	now := time.Now()
	if on {
		rt.writeEvent(stream.RecordEvent{Type: stream.EventRecordOn, Timestamp: now, Bytes: int(gap)})
	} else {
		rt.writeEvent(stream.RecordEvent{Type: stream.EventRecordOff, Timestamp: now})
	}
	return rt.writeMetadata()
}

func (rt *runtime) startCommand() error {
	// A restarted session keeps the history it chose to record, so the file is
	// appended to. Without --record nothing is opened: no stream.rec, no event
	// file, and the live session works exactly the same.
	if rt.config.Record {
		if err := rt.openRecording(); err != nil {
			return err
		}
	}

	command := rt.config.Command
	if len(command) == 0 {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/sh"
		}
		command = []string{shell}
	}
	command, extraEnv, err := rt.prepareCommand(command)
	if err != nil {
		return err
	}

	rows, cols := normalizeStartupSize(rt.config.Rows, rt.config.Cols)

	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env = buildChildEnv(rt.config.Name, rows, cols, extraEnv...)
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
	if err != nil {
		return fmt.Errorf("start pty command: %w", err)
	}

	rt.cmd = cmd
	rt.ptmx = ptmx
	rt.term.SetResponseWriter(ptmx)
	rt.state.Running = true
	rt.state.PID = cmd.Process.Pid
	rt.state.RecordPath = rt.paths.RecordPath
	rt.state.StartedAt = time.Now()
	rt.state.Rows = rows
	rt.state.Cols = cols

	if err := rt.writeMetadata(); err != nil {
		return err
	}
	// The initial geometry is an event of its own: a stopped session is rebuilt
	// from the events, and the final rows/cols in session.json are not the size
	// the first output was rendered at.
	rt.writeEvent(stream.RecordEvent{
		Type:      stream.EventResize,
		Timestamp: time.Now(),
		Rows:      rows,
		Cols:      cols,
	})

	go rt.writeRecordLoop()
	go rt.capturePTY()
	go rt.waitChild()
	return nil
}

func (rt *runtime) prepareCommand(command []string) ([]string, []string, error) {
	if rt.config.NoPrompt {
		return command, nil, nil
	}
	if len(command) != 1 {
		return command, nil, nil
	}
	switch filepath.Base(command[0]) {
	case "bash":
		rcPath, err := rt.writeInjectedBashRC()
		if err != nil {
			return nil, nil, err
		}
		return []string{command[0], "--rcfile", rcPath, "-i"}, nil, nil
	case "sh", "ash":
		envPath, err := rt.writeInjectedShEnv()
		if err != nil {
			return nil, nil, err
		}
		extraEnv := []string{"ENV=" + envPath}
		if original := os.Getenv("ENV"); original != "" {
			extraEnv = append(extraEnv, "REMU_ORIG_ENV="+original)
		}
		return command, extraEnv, nil
	default:
		return command, nil, nil
	}
}

func buildChildEnv(sessionName string, rows, cols int, extraEnv ...string) []string {
	env := append([]string(nil), os.Environ()...)
	term := os.Getenv("TERM")
	if term == "" || term == "dumb" {
		env = upsertEnv(env, "TERM", defaultTerm)
	}
	env = upsertEnv(env, "REMU_SESSION", sessionName)
	env = upsertEnv(env, "LINES", fmt.Sprintf("%d", rows))
	env = upsertEnv(env, "COLUMNS", fmt.Sprintf("%d", cols))
	for _, kv := range extraEnv {
		key, value, ok := strings.Cut(kv, "=")
		if !ok {
			env = append(env, kv)
			continue
		}
		env = upsertEnv(env, key, value)
	}
	return env
}

func normalizeStartupSize(rows, cols int) (int, int) {
	if rows <= 0 {
		rows = termstate.DefaultRows
	}
	if cols <= 0 {
		cols = termstate.DefaultCols
	}
	return rows, cols
}

func upsertEnv(env []string, key, value string) []string {
	prefix := key + "="
	for i, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func (rt *runtime) writeInjectedBashRC() (string, error) {
	rcPath := filepath.Join(rt.paths.SessionDir, "bashrc.injected")
	content := strings.Join([]string{
		"# remu injected bashrc",
		"if [ -f /etc/bash.bashrc ]; then . /etc/bash.bashrc; fi",
		"if [ -f \"$HOME/.bashrc\" ]; then . \"$HOME/.bashrc\"; fi",
		"case \"$PS1\" in",
		"  \"[remu:${REMU_SESSION}] \"*) ;;",
		"  *) PS1=\"[remu:${REMU_SESSION}] ${PS1}\" ;;",
		"esac",
		"",
	}, "\n")
	if err := os.WriteFile(rcPath, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("write injected bashrc: %w", err)
	}
	return rcPath, nil
}

func (rt *runtime) writeInjectedShEnv() (string, error) {
	envPath := filepath.Join(rt.paths.SessionDir, "shenv.injected")
	content := strings.Join([]string{
		"# remu injected sh env",
		"if [ -n \"$REMU_ORIG_ENV\" ] && [ -f \"$REMU_ORIG_ENV\" ]; then . \"$REMU_ORIG_ENV\"; fi",
		"case \"$PS1\" in",
		"  \"[remu:${REMU_SESSION}] \"*) ;;",
		"  *) PS1=\"[remu:${REMU_SESSION}] ${PS1:-\\$ }\" ;;",
		"esac",
		"",
	}, "\n")
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("write injected sh env: %w", err)
	}
	return envPath, nil
}

func (rt *runtime) serve() error {
	ln, err := net.Listen("unix", rt.paths.SocketPath)
	if err != nil {
		return fmt.Errorf("listen on control socket: %w", err)
	}
	// Publish the listener before looking at the child state: waitChild closes
	// it to wake Accept, and publishing first means a child that died during
	// startup can no longer leave the daemon blocked on a socket nobody uses.
	rt.mu.Lock()
	rt.ln = ln
	stopped := !rt.state.Running
	rt.mu.Unlock()
	if stopped {
		_ = ln.Close()
		_ = os.Remove(rt.paths.SocketPath)
		return nil
	}
	defer ln.Close()
	if err := os.Chmod(rt.paths.SocketPath, 0o600); err != nil {
		return err
	}

	for {
		conn, err := ln.Accept()
		if err != nil {
			if !rt.isRunning() {
				return nil
			}
			continue
		}
		go rt.handleConn(conn)
	}
}

func (rt *runtime) handleConn(conn net.Conn) {
	defer conn.Close()
	dec := json.NewDecoder(conn)

	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		_ = conn.Close()
		return
	}
	var probe struct {
		Type protocol.MessageType `json:"type"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		_ = sessionError(conn, "invalid control message")
		return
	}

	switch probe.Type {
	case protocol.MessageStatusReq:
		_ = rt.handleStatusConn(conn)
	case protocol.MessageAttachReq:
		var req protocol.AttachRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			_ = sessionError(conn, "invalid attach request")
			return
		}
		_ = rt.handleAttachConn(conn, dec, req)
	case protocol.MessageAcquire:
		var req protocol.AcquireRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			_ = sessionError(conn, "invalid acquire request")
			return
		}
		_ = rt.handleAcquireConn(conn, req)
	case protocol.MessageRelease:
		var req protocol.ReleaseRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			_ = sessionError(conn, "invalid release request")
			return
		}
		_ = rt.handleReleaseConn(conn, req)
	case protocol.MessageDetachReq:
		var req protocol.DetachRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			_ = sessionError(conn, "invalid detach request")
			return
		}
		_ = rt.handleDetachConn(conn, req)
	case protocol.MessageStopReq:
		var req protocol.StopRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			_ = sessionError(conn, "invalid stop request")
			return
		}
		// Answer before going down: the caller must see that the request landed,
		// not a broken pipe racing the shutdown.
		_ = json.NewEncoder(conn).Encode(protocol.StopResponse{Type: protocol.MessageStopResp, OK: true})
		_ = conn.Close()
		go rt.shutdown()
	case protocol.MessageScreenReq:
		var req protocol.ScreenRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			_ = sessionError(conn, "invalid screen request")
			return
		}
		_ = rt.handleScreenConn(conn, req)
	case protocol.MessageStyledReq:
		var req protocol.StyledRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			_ = sessionError(conn, "invalid styled screen request")
			return
		}
		_ = rt.handleStyledConn(conn)
	case protocol.MessageSend:
		var req protocol.SendRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			_ = sessionError(conn, "invalid send request")
			return
		}
		_ = rt.handleSendConn(conn, req)
	case protocol.MessageRecordReq:
		var req protocol.RecordRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			_ = sessionError(conn, "invalid record request")
			return
		}
		_ = rt.handleRecordConn(conn, req)
	default:
		_ = sessionError(conn, "unsupported control message")
	}
}

func (rt *runtime) handleStatusConn(conn net.Conn) error {
	defer conn.Close()
	resp := protocol.StatusResponse{
		Type:  protocol.MessageStatusResp,
		OK:    true,
		State: rt.snapshotStatus(),
	}
	return json.NewEncoder(conn).Encode(resp)
}

func (rt *runtime) handleAttachConn(conn net.Conn, dec *json.Decoder, req protocol.AttachRequest) error {
	if req.ClientID == "" {
		return sessionError(conn, "client_id is required")
	}

	// Any failure after the client entered the session state must remove it
	// again: a ghost keeps the controller slot and blocks send without --force.
	attached := false
	defer func() {
		if !attached {
			rt.detachClient(req.ClientID)
		}
	}()

	client := control.ClientState{
		ID:         req.ClientID,
		AttachedAt: time.Now(),
		Rows:       req.Size.Rows,
		Cols:       req.Size.Cols,
	}
	attachMessage := ""

	rt.mu.Lock()
	rt.state = control.AttachClient(rt.state, client)
	if rt.state.Held {
		// Nothing to control any more: the screen is frozen, so say why.
		if attachMessage == "" {
			attachMessage = heldMessage(rt.state.ExitCode)
		}
	} else if req.WantControl {
		nextState, err := rt.applyAcquireLocked(req.ClientID, req.Force)
		if err == nil {
			rt.state = nextState
		} else {
			attachMessage = err.Error()
		}
	}
	current := rt.state.Clients[req.ClientID]
	status := rt.snapshotStatusLocked()
	rt.mu.Unlock()

	cc := newClientConn(req.ClientID, conn)
	if err := cc.encode(protocol.AttachResponse{
		Type:    protocol.MessageAttachResp,
		OK:      true,
		Message: attachMessage,
		Role:    current.Role,
		State:   status,
	}); err != nil {
		cc.close()
		return err
	}
	styled := rt.term.Styled()
	if styled.Text != "" {
		if err := cc.encode(protocol.OutputMessage{
			Type:    protocol.MessageOutput,
			Payload: termstate.RepaintStyledForTerminal(styled),
		}); err != nil {
			cc.close()
			return err
		}
	} else if backlog, err := readTail(rt.paths.RecordPath, attachBacklogBytes); err == nil && len(backlog) > 0 {
		if err := cc.encode(protocol.OutputMessage{
			Type:    protocol.MessageOutput,
			Payload: backlog,
		}); err != nil {
			cc.close()
			return err
		}
	}
	go rt.writeClient(cc)
	rt.mu.Lock()
	rt.clients[req.ClientID] = cc
	rt.mu.Unlock()
	attached = true

	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			rt.detachClient(req.ClientID)
			return nil
		}
		var env struct {
			Type protocol.MessageType `json:"type"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			rt.detachClient(req.ClientID)
			return err
		}
		switch env.Type {
		case protocol.MessageInput:
			var msg protocol.InputMessage
			if err := json.Unmarshal(raw, &msg); err != nil {
				rt.detachClient(req.ClientID)
				return err
			}
			_ = rt.handleInput(msg)
		case protocol.MessageResize:
			var msg protocol.ResizeMessage
			if err := json.Unmarshal(raw, &msg); err != nil {
				rt.detachClient(req.ClientID)
				return err
			}
			_ = rt.handleResize(msg)
		case protocol.MessageAcquire:
			var msg protocol.AcquireRequest
			if err := json.Unmarshal(raw, &msg); err != nil {
				rt.detachClient(req.ClientID)
				return err
			}
			_ = rt.handleAcquire(msg)
		case protocol.MessageRelease:
			var msg protocol.ReleaseRequest
			if err := json.Unmarshal(raw, &msg); err != nil {
				rt.detachClient(req.ClientID)
				return err
			}
			_ = rt.handleRelease(msg)
		case protocol.MessageDetach:
			rt.detachClient(req.ClientID)
			return nil
		default:
			_ = sessionError(conn, "unsupported attach message")
		}
	}
}

func (rt *runtime) handleInput(msg protocol.InputMessage) error {
	rt.mu.Lock()
	controllerID := rt.state.ControllerClientID
	held := rt.state.Held
	exitCode := rt.state.ExitCode
	rt.mu.Unlock()
	if held {
		return rt.sendError(msg.ClientID, heldMessage(exitCode))
	}
	if controllerID != msg.ClientID {
		return nil
	}
	_, err := rt.ptmx.Write(msg.Payload)
	return err
}

// heldMessage explains a held session in one sentence: why input does nothing
// and how to get out. It names the prefix command, not Ctrl-\: that key reaches
// the child now, and a hint for the wrong key is worse than none.
func heldMessage(exitCode *int) string {
	if exitCode != nil {
		return fmt.Sprintf("session is held: the child exited with %d; detach with the prefix key (default Ctrl-G d) or run remu kill", *exitCode)
	}
	return "session is held: the child has exited; detach with the prefix key (default Ctrl-G d) or run remu kill"
}

func (rt *runtime) handleResize(msg protocol.ResizeMessage) error {
	rt.mu.Lock()
	if rt.state.Held {
		// The child is gone; resizing would only invent a geometry nobody
		// renders.
		rt.mu.Unlock()
		return nil
	}
	if rt.state.ControllerClientID != msg.ClientID {
		rt.mu.Unlock()
		return nil
	}
	if rt.state.Rows == msg.Size.Rows && rt.state.Cols == msg.Size.Cols {
		rt.mu.Unlock()
		return nil
	}
	rt.state.Rows = msg.Size.Rows
	rt.state.Cols = msg.Size.Cols
	rt.term.Resize(msg.Size.Rows, msg.Size.Cols)
	if client, ok := rt.state.Clients[msg.ClientID]; ok {
		client.Rows = msg.Size.Rows
		client.Cols = msg.Size.Cols
		rt.state.Clients[msg.ClientID] = client
	}
	meta := rt.metadataLocked()
	rt.mu.Unlock()
	if err := pty.Setsize(rt.ptmx, &pty.Winsize{Rows: uint16(msg.Size.Rows), Cols: uint16(msg.Size.Cols)}); err != nil {
		return err
	}
	rt.writeEvent(stream.RecordEvent{
		Type:      stream.EventResize,
		Timestamp: time.Now(),
		Rows:      msg.Size.Rows,
		Cols:      msg.Size.Cols,
	})
	if rt.cmd != nil && rt.cmd.Process != nil {
		if err := syscall.Kill(-rt.cmd.Process.Pid, syscall.SIGWINCH); err != nil && err != syscall.ESRCH {
			return err
		}
	}
	return WriteMetadata(rt.paths.MetaPath, meta)
}

func (rt *runtime) handleSendConn(conn net.Conn, req protocol.SendRequest) error {
	defer conn.Close()
	if len(req.Payload) == 0 {
		return sessionErrorCode(conn, "", "empty payload")
	}

	rt.mu.Lock()
	running := rt.state.Running
	held := rt.state.Held
	exitCode := rt.state.ExitCode
	controllerID := rt.state.ControllerClientID
	ptmx := rt.ptmx
	rt.mu.Unlock()

	if held {
		return sessionErrorCode(conn, protocol.CodeSessionStopped, heldMessage(exitCode))
	}
	if !running || ptmx == nil {
		return sessionErrorCode(conn, protocol.CodeSessionStopped, "session is not running")
	}
	// send never takes control: it writes into the PTY input only, so an
	// attached controller keeps the session and is named on conflict.
	if controllerID != "" && !req.Force {
		return sessionErrorCode(conn, protocol.CodeControllerConflict, controllerID)
	}
	written, err := ptmx.Write(req.Payload)
	if err != nil {
		return sessionError(conn, fmt.Sprintf("write input: %v", err))
	}
	rt.markInput(req.From, written)
	return json.NewEncoder(conn).Encode(protocol.SendResponse{
		Type:  protocol.MessageSendResp,
		OK:    true,
		Bytes: written,
	})
}

// markInput records who wrote into the PTY and when. It stores no bytes on
// purpose: typed input can contain passwords. The terminal stays untouched,
// because every byte shown there would be input to the running program.
func (rt *runtime) markInput(from string, n int) {
	if from == "" {
		return
	}
	now := time.Now()
	rt.mu.Lock()
	rt.state.LastInputFrom = from
	rt.state.LastInputAt = now
	rt.mu.Unlock()
	rt.writeEvent(stream.RecordEvent{Type: stream.EventInput, Timestamp: now, From: from, Bytes: n})
	_ = rt.writeMetadata()
}

func (rt *runtime) handleScreenConn(conn net.Conn, req protocol.ScreenRequest) error {
	defer conn.Close()
	snapshot := rt.term.Snapshot()
	resp := protocol.ScreenResponse{
		Type: protocol.MessageScreenResp,
		OK:   true,
		Snapshot: protocol.ScreenSnapshot{
			Rows:      snapshot.Rows,
			Cols:      snapshot.Cols,
			CursorRow: snapshot.CursorRow,
			CursorCol: snapshot.CursorCol,
			Alternate: snapshot.Alternate,
			Text:      snapshot.Text,
			UpdatedAt: snapshot.UpdatedAt,
		},
	}
	if req.History > 0 {
		resp.History = rt.term.History(req.History)
	}
	return json.NewEncoder(conn).Encode(resp)
}

func (rt *runtime) handleStyledConn(conn net.Conn) error {
	defer conn.Close()
	styled := rt.term.Styled()
	screen := protocol.StyledScreen{
		Version:   styled.Version,
		Rows:      styled.Rows,
		Cols:      styled.Cols,
		CursorRow: styled.CursorRow,
		CursorCol: styled.CursorCol,
		Alternate: styled.Alternate,
		Text:      styled.Text,
		UpdatedAt: styled.UpdatedAt,
		Spans:     make([]protocol.StyledSpan, 0, len(styled.Spans)),
	}
	for _, span := range styled.Spans {
		screen.Spans = append(screen.Spans, protocol.StyledSpan{
			Row:           span.Row,
			Col:           span.Col,
			Text:          span.Text,
			Fg:            span.Fg,
			Bg:            span.Bg,
			Bold:          span.Bold,
			Dim:           span.Dim,
			Italic:        span.Italic,
			Reverse:       span.Reverse,
			Strikethrough: span.Strikethrough,
			Underline:     span.Underline,
			Link:          span.Link,
		})
	}
	return json.NewEncoder(conn).Encode(protocol.StyledResponse{
		Type:   protocol.MessageStyledResp,
		OK:     true,
		Screen: screen,
	})
}

func (rt *runtime) handleAcquire(msg protocol.AcquireRequest) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	state, err := rt.applyAcquireLocked(msg.ClientID, msg.Force)
	if err != nil {
		return rt.sendError(msg.ClientID, err.Error())
	}
	rt.state = state
	return rt.broadcastStatusLocked()
}

func (rt *runtime) handleRelease(msg protocol.ReleaseRequest) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	state, err := rt.applyReleaseLocked(msg.ClientID)
	if err != nil {
		return rt.sendError(msg.ClientID, err.Error())
	}
	rt.state = state
	return rt.broadcastStatusLocked()
}

func (rt *runtime) handleAcquireConn(conn net.Conn, msg protocol.AcquireRequest) error {
	defer conn.Close()
	rt.mu.Lock()
	state, err := rt.applyAcquireLocked(msg.ClientID, msg.Force)
	if err == nil {
		rt.state = state
		err = rt.broadcastStatusLocked()
	}
	rt.mu.Unlock()
	if err != nil {
		return sessionError(conn, err.Error())
	}
	return json.NewEncoder(conn).Encode(protocol.StatusResponse{
		Type:  protocol.MessageStatusResp,
		OK:    true,
		State: rt.snapshotStatus(),
	})
}

func (rt *runtime) handleReleaseConn(conn net.Conn, msg protocol.ReleaseRequest) error {
	defer conn.Close()
	rt.mu.Lock()
	state, err := rt.applyReleaseLocked(msg.ClientID)
	if err == nil {
		rt.state = state
		err = rt.broadcastStatusLocked()
	}
	rt.mu.Unlock()
	if err != nil {
		return sessionError(conn, err.Error())
	}
	return json.NewEncoder(conn).Encode(protocol.StatusResponse{
		Type:  protocol.MessageStatusResp,
		OK:    true,
		State: rt.snapshotStatus(),
	})
}

func (rt *runtime) handleDetach(msg protocol.DetachRequest) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if _, ok := rt.state.Clients[msg.ClientID]; !ok {
		return fmt.Errorf("unknown client")
	}
	if c, ok := rt.clients[msg.ClientID]; ok {
		c.close()
		delete(rt.clients, msg.ClientID)
	}
	rt.state = control.DetachClient(rt.state, msg.ClientID)
	return rt.broadcastStatusLocked()
}

func (rt *runtime) handleDetachConn(conn net.Conn, msg protocol.DetachRequest) error {
	defer conn.Close()
	if err := rt.handleDetach(msg); err != nil {
		return sessionError(conn, err.Error())
	}
	return json.NewEncoder(conn).Encode(protocol.StatusResponse{
		Type:  protocol.MessageStatusResp,
		OK:    true,
		State: rt.snapshotStatus(),
	})
}

func (rt *runtime) detachClient(clientID string) {
	rt.mu.Lock()
	if c, ok := rt.clients[clientID]; ok {
		c.close()
		delete(rt.clients, clientID)
	}
	rt.state = control.DetachClient(rt.state, clientID)
	_ = rt.broadcastStatusLocked()
	rt.mu.Unlock()
}

func (rt *runtime) capturePTY() {
	defer close(rt.recordCh)
	buf := make([]byte, 16*1024)
	for {
		n, err := rt.ptmx.Read(buf)
		if n > 0 {
			chunk := append([]byte(nil), buf[:n]...)
			filtered, replies := rt.queries.Process(chunk)
			rt.term.Feed(chunk)
			rt.recordOutput(chunk)
			for _, reply := range replies {
				_, _ = rt.ptmx.Write(reply)
			}
			rt.mu.Lock()
			rt.state.LastOutputAt = time.Now()
			clients := make([]*clientConn, 0, len(rt.clients))
			for _, client := range rt.clients {
				clients = append(clients, client)
			}
			rt.mu.Unlock()
			msg := protocol.OutputMessage{
				Type:    protocol.MessageOutput,
				Payload: filtered,
			}
			if len(filtered) > 0 {
				for _, client := range clients {
					if !client.trySend(msg) {
						go rt.detachClient(client.id)
					}
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// metadataWriteInterval keeps session.json fresh without rewriting it for every
// PTY chunk: a fast child produced thousands of temp-file renames per second.
const metadataWriteInterval = 500 * time.Millisecond

func (rt *runtime) writeRecordLoop() {
	defer close(rt.recordDone)
	lastMetadata := time.Time{}
	writeMetadata := func() {
		rt.mu.Lock()
		meta := rt.metadataLocked()
		rt.mu.Unlock()
		_ = WriteMetadata(rt.paths.MetaPath, meta)
		lastMetadata = time.Now()
	}
	for chunk := range rt.recordCh {
		// record can be opened later by "record on", so the file is read under
		// the lock that openRecording takes.
		rt.mu.Lock()
		rec := rt.record
		rt.mu.Unlock()
		if rec == nil {
			continue
		}
		written, err := rec.Write(chunk)
		if err != nil {
			fmt.Fprintf(rt.daemonLogWriter(), "remu: write recording: %v\n", err)
		}
		rt.mu.Lock()
		rt.state.BytesRecorded += int64(written)
		rt.mu.Unlock()
		if time.Since(lastMetadata) >= metadataWriteInterval {
			writeMetadata()
		}
	}
	// The final size must reach the disk even when the loop ran shorter than the
	// interval.
	writeMetadata()
}

// recordOutput appends the event and queues the bytes for the recording. The
// event carries offset and length instead of the bytes themselves: the raw
// stream already holds them, and doubling every chunk made the event file the
// larger of the two. The cap is applied here so the length in the event always
// matches what the file received.
//
// The decision to record and the offset both happen under rt.mu, because
// record on/off can change them from a control goroutine. The event is written
// with writeEventRaw: the decision was made here, and a switch that lands in
// between must not leave bytes in the file without an event pointing at them.
func (rt *runtime) recordOutput(chunk []byte) {
	rt.mu.Lock()
	if !rt.state.Recording {
		rt.recordGap += int64(len(chunk))
		rt.mu.Unlock()
		return
	}
	if rt.recordCapped {
		rt.mu.Unlock()
		return
	}
	recorded := rt.recordQueued
	limit := rt.recordLimit
	data := chunk
	if limit > 0 {
		remaining := limit - recorded
		if remaining <= 0 {
			rt.mu.Unlock()
			rt.cutRecording(recorded)
			return
		}
		if int64(len(data)) > remaining {
			data = data[:remaining]
		}
	}
	offset := recorded
	rt.recordQueued = recorded + int64(len(data))
	capped := limit > 0 && rt.recordQueued >= limit
	rt.mu.Unlock()

	rt.writeEventRaw(stream.RecordEvent{
		Type:      stream.EventOutput,
		Timestamp: time.Now(),
		Offset:    &offset,
		Length:    len(data),
	})
	rt.recordCh <- append([]byte(nil), data...)
	if capped {
		rt.cutRecording(offset + int64(len(data)))
	}
}

// cutRecording announces the cap once. The marker goes into the event file so a
// replay can tell a short recording from a lost one.
func (rt *runtime) cutRecording(recorded int64) {
	rt.mu.Lock()
	if rt.recordCapped {
		rt.mu.Unlock()
		return
	}
	rt.recordCapped = true
	limit := rt.recordLimit
	rt.mu.Unlock()

	fmt.Fprintf(rt.daemonLogWriter(), "remu: recording stopped at %d bytes (limit %d); the session keeps running\n", recorded, limit)
	rt.writeEvent(stream.RecordEvent{
		Type:      stream.EventRecordCap,
		Timestamp: time.Now(),
		Bytes:     int(recorded),
		Limit:     limit,
	})
	rt.mu.Lock()
	meta := rt.metadataLocked()
	rt.mu.Unlock()
	_ = WriteMetadata(rt.paths.MetaPath, meta)
}

func (rt *runtime) recordedBytes() int64 {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.state.BytesRecorded
}

func (rt *runtime) recordingCapped() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.recordCapped
}

func (rt *runtime) waitChild() {
	_ = rt.cmd.Wait()
	exitCode := 0
	if rt.cmd.ProcessState != nil {
		exitCode = rt.cmd.ProcessState.ExitCode()
	}

	rt.mu.Lock()
	now := time.Now()
	rt.state.EndedAt = &now
	rt.state.ExitCode = &exitCode
	if rt.config.Hold {
		// Hold keeps the session: Running stays true so the socket stays open,
		// Held marks that only the frozen screen is left. Clients keep their
		// attachment and get the new status.
		rt.state.Held = true
		meta := rt.metadataLocked()
		status := rt.snapshotStatusLocked()
		clients := make([]*clientConn, 0, len(rt.clients))
		for _, client := range rt.clients {
			clients = append(clients, client)
		}
		rt.mu.Unlock()
		_ = WriteMetadata(rt.paths.MetaPath, meta)
		rt.writeEvent(stream.RecordEvent{
			Type:      stream.EventExit,
			Timestamp: time.Now(),
			Code:      &exitCode,
		})
		for _, client := range clients {
			if !client.trySend(protocol.StatusResponse{
				Type:  protocol.MessageStatusResp,
				OK:    true,
				State: status,
			}) {
				go rt.detachClient(client.id)
			}
		}
		return
	}

	rt.state.Running = false
	rt.state.EndedAt = &now
	rt.state.ExitCode = &exitCode
	meta := rt.metadataLocked()
	clients := make([]*clientConn, 0, len(rt.clients))
	for _, client := range rt.clients {
		clients = append(clients, client)
	}
	for _, client := range clients {
		_ = client.trySend(protocol.StatusResponse{
			Type:  protocol.MessageStatusResp,
			OK:    true,
			State: rt.snapshotStatusLocked(),
		})
		client.close()
	}
	rt.mu.Unlock()
	_ = WriteMetadata(rt.paths.MetaPath, meta)
	rt.writeEvent(stream.RecordEvent{
		Type:      stream.EventExit,
		Timestamp: time.Now(),
		Code:      &exitCode,
	})
	rt.mu.Lock()
	ln := rt.ln
	rt.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
	_ = os.Remove(rt.paths.SocketPath)
}

func (rt *runtime) snapshotStatus() protocol.Status {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.snapshotStatusLocked()
}

func (rt *runtime) snapshotStatusLocked() protocol.Status {
	clients := make([]protocol.ClientStatus, 0, len(rt.state.Clients))
	for _, client := range rt.state.Clients {
		clients = append(clients, protocol.ClientStatus{
			ID:         client.ID,
			Role:       client.Role,
			AttachedAt: client.AttachedAt,
			Rows:       client.Rows,
			Cols:       client.Cols,
		})
	}
	return protocol.Status{
		Name:               rt.state.Name,
		Running:            rt.state.Running,
		PID:                rt.state.PID,
		ControllerClientID: rt.state.ControllerClientID,
		LastControllerID:   rt.state.LastControllerID,
		Clients:            clients,
		Rows:               rt.state.Rows,
		Cols:               rt.state.Cols,
		RecordPath:         rt.state.RecordPath,
		Recording:          rt.state.Recording,
		StartedAt:          rt.state.StartedAt,
		EndedAt:            rt.state.EndedAt,
		BytesRecorded:      rt.state.BytesRecorded,
		LastOutputAt:       rt.state.LastOutputAt,
		Command:            rt.config.Command,
		ExitCode:           rt.state.ExitCode,
		Held:               rt.state.Held,
		LastInputFrom:      rt.state.LastInputFrom,
		LastInputAt:        timePtr(rt.state.LastInputAt),
	}
}

// timePtr turns the zero time into nil so it disappears from JSON.
func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (rt *runtime) sendError(clientID, msg string) error {
	// The map is written by attach, detach and resize; reading it without the
	// lock races with them and crashes the runtime with "concurrent map read
	// and map write".
	rt.mu.Lock()
	client, ok := rt.clients[clientID]
	rt.mu.Unlock()
	if !ok {
		return nil
	}
	if !client.trySend(protocol.ErrorMessage{
		Type:    protocol.MessageError,
		Message: msg,
	}) {
		go rt.detachClient(clientID)
	}
	return nil
}

func (rt *runtime) applyAcquireLocked(clientID string, force bool) (control.SessionState, error) {
	return control.Acquire(rt.state, clientID, force)
}

func (rt *runtime) applyReleaseLocked(clientID string) (control.SessionState, error) {
	return control.Release(rt.state, clientID)
}

func (rt *runtime) broadcastStatusLocked() error {
	state := rt.snapshotStatusLocked()
	for _, client := range rt.clients {
		if !client.trySend(protocol.StatusResponse{
			Type:  protocol.MessageStatusResp,
			OK:    true,
			State: state,
		}) {
			go rt.detachClient(client.id)
		}
	}
	return nil
}

func (rt *runtime) writeMetadata() error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.writeMetadataLocked()
}

func (rt *runtime) writeMetadataLocked() error {
	return WriteMetadata(rt.paths.MetaPath, rt.metadataLocked())
}

func (rt *runtime) isRunning() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.state.Running
}

func (rt *runtime) cleanup() {
	if rt.recordDone != nil {
		<-rt.recordDone
	}
	if rt.ptmx != nil {
		_ = rt.ptmx.Close()
	}
	if rt.record != nil {
		_ = rt.record.Close()
	}
	if rt.events != nil {
		_ = rt.events.Close()
	}
	if rt.logFile != nil {
		_ = rt.logFile.Close()
	}
}

// writeEvent appends one line to the event file. Events are written under a
// mutex so output, resize and exit keep their order in the file.
func (rt *runtime) writeEvent(ev stream.RecordEvent) {
	// Everything except the switch events only belongs in a file that is
	// actually recording.
	rt.mu.Lock()
	recording := rt.state.Recording
	rt.mu.Unlock()
	if !recording && ev.Type != stream.EventRecordOn && ev.Type != stream.EventRecordOff {
		return
	}
	rt.writeEventRaw(ev)
}

// writeEventRaw appends without asking whether recording is on. The caller has
// already decided: recordOutput holds the decision from its own lock, and the
// switch events must survive the flip they describe.
func (rt *runtime) writeEventRaw(ev stream.RecordEvent) {
	rt.eventsMu.Lock()
	defer rt.eventsMu.Unlock()
	if rt.events == nil {
		return
	}
	_ = stream.WriteEvent(rt.events, ev)
}

func (rt *runtime) metadataLocked() Metadata {
	return Metadata{
		Name:          rt.state.Name,
		PID:           rt.state.PID,
		Running:       rt.state.Running,
		SocketPath:    rt.paths.SocketPath,
		RecordPath:    rt.paths.RecordPath,
		Recording:     rt.state.Recording,
		Rows:          rt.state.Rows,
		Cols:          rt.state.Cols,
		StartedAt:     rt.state.StartedAt,
		EndedAt:       rt.state.EndedAt,
		Command:       rt.config.Command,
		NoPrompt:      rt.config.NoPrompt,
		BytesRecorded: rt.state.BytesRecorded,
		ExitCode:      rt.state.ExitCode,
		Held:          rt.state.Held,
		LastInputFrom: rt.state.LastInputFrom,
		LastInputAt:   timePtr(rt.state.LastInputAt),
		DaemonPID:     os.Getpid(),
	}
}

// handleRecordConn switches the durable recording and answers with the state
// after the switch, so `remu record on` can print what is now true.
func (rt *runtime) handleRecordConn(conn net.Conn, req protocol.RecordRequest) error {
	if err := rt.setRecording(req.On); err != nil {
		return sessionError(conn, err.Error())
	}
	rt.mu.Lock()
	status := rt.snapshotStatusLocked()
	rt.mu.Unlock()
	return json.NewEncoder(conn).Encode(protocol.RecordResponse{
		Type:          protocol.MessageRecordResp,
		OK:            true,
		Recording:     status.Recording,
		BytesRecorded: status.BytesRecorded,
	})
}

func sessionError(conn net.Conn, msg string) error {
	return sessionErrorCode(conn, "", msg)
}

func sessionErrorCode(conn net.Conn, code, msg string) error {
	return json.NewEncoder(conn).Encode(protocol.ErrorMessage{
		Type:    protocol.MessageError,
		Code:    code,
		Message: msg,
	})
}

func (rt *runtime) ensureSocketAvailable() error {
	if _, err := os.Stat(rt.paths.SocketPath); err == nil {
		if conn, err := DialControl(rt.paths.SocketPath); err == nil {
			_ = conn.Close()
			return fmt.Errorf("session %q already exists and is running", rt.config.Name)
		}
		if err := os.Remove(rt.paths.SocketPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove stale control socket: %w", err)
		}
	}
	return nil
}

func newClientConn(id string, conn net.Conn) *clientConn {
	return &clientConn{
		id:     id,
		conn:   conn,
		enc:    json.NewEncoder(conn),
		sendCh: make(chan any, clientSendQueueSize),
		done:   make(chan struct{}),
	}
}

// clientSendTimeout is how long a chunk may wait for a client that is behind.
// A full queue used to detach the client at once, which a slow reader (a
// machine under load, a terminal that redraws slowly) hit during a burst of
// output and lost the session for.
const clientSendTimeout = 250 * time.Millisecond

func (c *clientConn) trySend(msg any) bool {
	select {
	case <-c.done:
		return false
	default:
	}
	select {
	case <-c.done:
		return false
	case c.sendCh <- msg:
		return true
	default:
	}
	timer := time.NewTimer(clientSendTimeout)
	defer timer.Stop()
	select {
	case <-c.done:
		return false
	case c.sendCh <- msg:
		return true
	case <-timer.C:
		return false
	}
}

func (c *clientConn) close() {
	c.once.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

func (c *clientConn) encode(msg any) error {
	if err := c.conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	defer c.conn.SetWriteDeadline(time.Time{})
	return c.enc.Encode(msg)
}

func (rt *runtime) writeClient(client *clientConn) {
	for {
		select {
		case <-client.done:
			return
		case msg := <-client.sendCh:
			if err := client.encode(msg); err != nil {
				client.close()
				rt.detachClient(client.id)
				return
			}
		}
	}
}

func readTail(path string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size == 0 {
		return nil, nil
	}

	start := int64(0)
	if size > maxBytes {
		start = size - maxBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// daemonArgs builds the daemon command line. The record cap is always passed,
// including a deliberate zero: leaving it out let the daemon fall back to its
// 64 MiB default, so "--record-max 0" meant the opposite of what it says.
func daemonArgs(cfg Config) []string {
	args := []string{"daemon", cfg.Name}
	if cfg.NoPrompt {
		args = append(args, "--no-prompt")
	}
	if cfg.Hold {
		args = append(args, "--hold")
	}
	if cfg.Record {
		args = append(args, "--record")
	}
	args = append(args, "--record-max", strconv.FormatInt(cfg.RecordMaxBytes, 10))
	// Always pass the ring size, even when it is zero: a daemon that is not
	// told keeps no history, and a condition "> 0" would let the documented
	// zero mean the opposite.
	args = append(args, "--history", strconv.Itoa(cfg.HistoryLines))
	return args
}

func SpawnDaemon(binary string, cfg Config) error {
	paths, err := ResolvePaths(cfg.Name)
	if err != nil {
		return err
	}
	if err := EnsureDir(paths.SessionDir); err != nil {
		return err
	}

	args := daemonArgs(cfg)
	if cfg.SocketPath != "" {
		args = append(args, "--socket", cfg.SocketPath)
	}
	if cfg.Rows > 0 {
		args = append(args, "--rows", fmt.Sprintf("%d", cfg.Rows))
	}
	if cfg.Cols > 0 {
		args = append(args, "--cols", fmt.Sprintf("%d", cfg.Cols))
	}
	if len(cfg.Command) > 0 {
		args = append(args, "--")
		args = append(args, cfg.Command...)
	}

	cmd := exec.Command(binary, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil

	logPath := filepath.Join(paths.SessionDir, "daemon.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile

	startErr := cmd.Start()
	// The child holds its own copy; keeping the parent's open leaks one file
	// descriptor per daemon started from this process.
	_ = logFile.Close()
	return startErr
}
