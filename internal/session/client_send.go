package session

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
)

// ErrSessionNotRunning means the session has no live control socket.
var ErrSessionNotRunning = errors.New("session not found or not running")

// ErrControllerConflict means an attached client currently owns input.
var ErrControllerConflict = errors.New("controller conflict")

type ControllerConflictError struct {
	Session    string
	Controller string
}

func (e *ControllerConflictError) Error() string {
	return fmt.Sprintf("session %q is controlled by %s; release control or use --force", e.Session, e.Controller)
}

func (e *ControllerConflictError) Unwrap() error {
	return ErrControllerConflict
}

// StoppedError carries the daemon's own reason for refusing input while still
// matching ErrSessionNotRunning, so the exit code stays 3 and the message stays
// readable.
type StoppedError struct {
	Message string
}

func (e *StoppedError) Error() string { return e.Message }
func (e *StoppedError) Unwrap() error { return ErrSessionNotRunning }

// SendInput writes payload into the session's PTY input without attaching.
// It never takes control of the session.
func SendInput(paths Paths, sessionName string, payload []byte, force bool) (int, error) {
	return SendInputFrom(paths, sessionName, payload, force, "")
}

// SendInputFrom is SendInput with a mark: from names who typed (cli, agent,
// tmux). The daemon records the mark next to the event and in the metadata; the
// running program never sees it.
func SendInputFrom(paths Paths, sessionName string, payload []byte, force bool, from string) (int, error) {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, fmt.Errorf("%w: %s", ErrSessionNotRunning, sessionName)
		}
		return 0, fmt.Errorf("dial session %q: %w", sessionName, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return 0, err
	}
	if err := SendJSON(conn, protocol.SendRequest{
		Type:    protocol.MessageSend,
		Session: sessionName,
		Payload: payload,
		Force:   force,
		From:    from,
	}); err != nil {
		return 0, err
	}

	resp, err := ReadJSON[struct {
		Type    protocol.MessageType `json:"type"`
		Code    string               `json:"code"`
		Message string               `json:"message"`
		Bytes   int                  `json:"bytes"`
	}](conn)
	if err != nil {
		return 0, err
	}
	if resp.Type == protocol.MessageError {
		switch resp.Code {
		case protocol.CodeSessionStopped:
			// The daemon knows why it refuses (a held session names the exit
			// code); keep that sentence instead of a generic one.
			if resp.Message != "" {
				return 0, &StoppedError{Message: resp.Message}
			}
			return 0, fmt.Errorf("%w: %s", ErrSessionNotRunning, sessionName)
		case protocol.CodeControllerConflict:
			return 0, &ControllerConflictError{Session: sessionName, Controller: resp.Message}
		default:
			return 0, errors.New(resp.Message)
		}
	}
	if resp.Type != protocol.MessageSendResp {
		return 0, fmt.Errorf("unexpected response %q", resp.Type)
	}
	return resp.Bytes, nil
}

// ControllerConflictController reports the controller id carried by a
// ControllerConflictError, or the whole message for other errors.
func ControllerConflictController(err error) string {
	var conflict *ControllerConflictError
	if errors.As(err, &conflict) {
		return conflict.Controller
	}
	return ""
}
