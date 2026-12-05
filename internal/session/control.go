package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
)

func DialControl(socketPath string) (net.Conn, error) {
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

func ReadJSON[T any](conn net.Conn) (T, error) {
	var out T
	reader := bufio.NewReader(conn)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(line, &out); err != nil {
		return out, err
	}
	return out, nil
}

func QueryStatus(paths Paths, sessionName string) (protocol.Status, error) {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return protocol.Status{}, err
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

func QueryScreen(paths Paths, sessionName string) (protocol.ScreenSnapshot, error) {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	if err := SendJSON(conn, protocol.ScreenRequest{
		Type:    protocol.MessageScreenReq,
		Session: sessionName,
	}); err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	resp, err := ReadJSON[protocol.ScreenResponse](conn)
	if err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	if !resp.OK {
		return protocol.ScreenSnapshot{}, fmt.Errorf("%s", resp.Message)
	}
	return resp.Snapshot, nil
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
