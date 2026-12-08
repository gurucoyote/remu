package session

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
)

// maxSocketPath is the kernel limit for a unix socket path: sun_path holds 108
// bytes including the terminating NUL.
const maxSocketPath = 107

func DialControl(socketPath string) (net.Conn, error) {
	if len(socketPath) > maxSocketPath {
		return nil, fmt.Errorf("control socket path is %d bytes, the limit is %d; use a shorter cache dir (XDG_CACHE_HOME) or --socket", len(socketPath), maxSocketPath)
	}
	return net.Dial("unix", socketPath)
}

func SendJSON(conn net.Conn, msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}
	data = append(data, '\n')
	_, err = conn.Write(data)
	return err
}

// maxControlMessage bounds one JSON line; a peer that never sends a newline must
// not grow our memory without end.
const maxControlMessage = 8 << 20

// ReadJSON reads exactly one message and nothing beyond it. It reads byte by
// byte on purpose: a buffered reader swallows the next message when two arrive
// in one packet, and the following call would then block on a socket that has
// nothing left to send. Control messages are small; a large styled screen pays
// a few milliseconds for correctness.
func ReadJSON[T any](conn net.Conn) (T, error) {
	var out T
	line, err := readMessageLine(conn)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(line, &out); err != nil {
		return out, err
	}
	return out, nil
}

func readMessageLine(conn net.Conn) ([]byte, error) {
	line := make([]byte, 0, 256)
	var one [1]byte
	for {
		n, err := conn.Read(one[:])
		if n > 0 {
			if one[0] == '\n' {
				return line, nil
			}
			line = append(line, one[0])
			if len(line) > maxControlMessage {
				return nil, fmt.Errorf("control message exceeds %d bytes without a newline", maxControlMessage)
			}
		}
		if err != nil {
			return nil, err
		}
	}
}

func QueryStatus(paths Paths, sessionName string) (protocol.Status, error) {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return protocol.Status{}, explainDialFailure(sessionName, paths, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return protocol.Status{}, err
	}
	if err := SendJSON(conn, protocol.StatusRequest{
		Type:    protocol.MessageStatusReq,
		Session: sessionName,
	}); err != nil {
		return protocol.Status{}, err
	}
	resp, err := ReadJSON[protocol.StatusResponse](conn)
	if err != nil {
		return protocol.Status{}, err
	}
	if !resp.OK {
		return protocol.Status{}, fmt.Errorf("%s", resp.Message)
	}
	return resp.State, nil
}

// SetRecording switches the durable recording of a running session on or off.
// The answer carries the state after the switch, so a client never has to guess.
func SetRecording(paths Paths, sessionName string, on bool) (protocol.RecordResponse, error) {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return protocol.RecordResponse{}, explainDialFailure(sessionName, paths, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return protocol.RecordResponse{}, err
	}
	if err := SendJSON(conn, protocol.RecordRequest{
		Type:    protocol.MessageRecordReq,
		Session: sessionName,
		On:      on,
	}); err != nil {
		return protocol.RecordResponse{}, err
	}
	resp, err := ReadJSON[protocol.RecordResponse](conn)
	if err != nil {
		return protocol.RecordResponse{}, err
	}
	if !resp.OK {
		return resp, fmt.Errorf("%s", resp.Message)
	}
	return resp, nil
}

// QueryScreen asks a running session for its rendered screen.
func QueryScreen(paths Paths, sessionName string) (protocol.ScreenSnapshot, error) {
	snapshot, _, err := QueryScreenWithHistory(paths, sessionName, 0)
	return snapshot, err
}

// QueryScreenWithHistory asks for the screen plus up to history scrolled-off
// lines above it.
func QueryScreenWithHistory(paths Paths, sessionName string, history int) (protocol.ScreenSnapshot, []string, error) {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return protocol.ScreenSnapshot{}, nil, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return protocol.ScreenSnapshot{}, nil, err
	}
	if err := SendJSON(conn, protocol.ScreenRequest{
		Type:    protocol.MessageScreenReq,
		Session: sessionName,
		History: history,
	}); err != nil {
		return protocol.ScreenSnapshot{}, nil, err
	}
	resp, err := ReadJSON[protocol.ScreenResponse](conn)
	if err != nil {
		return protocol.ScreenSnapshot{}, nil, err
	}
	if !resp.OK {
		return protocol.ScreenSnapshot{}, nil, fmt.Errorf("%s", resp.Message)
	}
	return resp.Snapshot, resp.History, nil
}

// QueryStyled asks a running session for the screen with attributes.
func QueryStyled(paths Paths, sessionName string) (protocol.StyledScreen, error) {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return protocol.StyledScreen{}, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return protocol.StyledScreen{}, err
	}
	if err := SendJSON(conn, protocol.StyledRequest{
		Type:    protocol.MessageStyledReq,
		Session: sessionName,
	}); err != nil {
		return protocol.StyledScreen{}, err
	}
	resp, err := ReadJSON[protocol.StyledResponse](conn)
	if err != nil {
		return protocol.StyledScreen{}, err
	}
	if !resp.OK {
		return protocol.StyledScreen{}, fmt.Errorf("%s", resp.Message)
	}
	return resp.Screen, nil
}

// WaitForControlSocket waits until the session's control socket answers. since
// is the moment the caller asked for the daemon to start: only metadata written
// after that point may declare the session dead, otherwise a freshly restarted
// session inherits the "stopped" verdict of the previous run with the same name.
func WaitForControlSocket(socketPath string, since time.Time, timeout time.Duration) error {
	metaPath := filepath.Join(filepath.Dir(socketPath), "session.json")
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(socketPath); err == nil {
			conn, dialErr := DialControl(socketPath)
			if dialErr == nil {
				_ = conn.Close()
				return nil
			}
		}
		// A child that exits immediately takes the socket with it; waiting on
		// would only produce a timeout that hides the real cause.
		if meta, err := ReadMetadata(metaPath); err == nil && !meta.Running && meta.StartedAt.After(since) {
			return fmt.Errorf("session %q ended before its control socket was ready: the command exited immediately (remove it with remu rm %s)", meta.Name, meta.Name)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for control socket %s", socketPath)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
