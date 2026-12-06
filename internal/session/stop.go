package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
)

// StopSession asks the daemon to end the session over the control socket. It is
// the only stop that works when the daemon runs inside the caller's process
// (the library mode a harness uses): a signal would hit the caller itself.
func StopSession(paths Paths, sessionName string, timeout time.Duration) error {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return err
	}
	defer conn.Close()
	if timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(timeout))
	}
	if err := json.NewEncoder(conn).Encode(protocol.StopRequest{Type: protocol.MessageStopReq, Session: sessionName}); err != nil {
		return err
	}
	var resp protocol.StopResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return err
	}
	if !resp.OK {
		return errors.New(resp.Message)
	}
	return WaitForSocketGone(paths.SocketPath, timeout)
}

// WaitForSocketGone waits until the daemon has removed its socket, which is the
// last thing shutdown does.
func WaitForSocketGone(socketPath string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(socketPath); os.IsNotExist(err) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("socket %s is still there after %s", socketPath, timeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
