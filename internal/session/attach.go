package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"sync"
	"time"

	"golang.org/x/term"

	"github.com/gurucoyote/remu/internal/protocol"
)

const (
	prefixKey  = 0x07 // Ctrl-G
	detachKey  = 0x1c // Ctrl-\
	acquireKey = 0x1d // Ctrl-]
	releaseKey = 0x1f // Ctrl-/
)

type AttachOptions struct {
	Session     string
	ClientID    string
	WantControl bool
	Force       bool
}

func AttachInteractive(ctx context.Context, paths Paths, opts AttachOptions) error {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return err
	}
	defer conn.Close()

	var writeMu sync.Mutex
	detached := make(chan struct{})
	var detachOnce sync.Once
	var roleMu sync.RWMutex
	currentRole := protocol.RoleViewer

	markDetached := func() {
		detachOnce.Do(func() {
			close(detached)
		})
	}
	isDetached := func() bool {
		select {
		case <-detached:
			return true
		default:
			return false
		}
	}
	send := func(msg any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return SendJSON(conn, msg)
	}
	// The poll below runs every 500 ms; a resize message per tick kept the daemon
	// busy with SIGWINCH, events and metadata for a size that never changed.
	lastRows, lastCols := -1, -1
	sendResize := func() {
		size, err := terminalSize()
		if err != nil {
			return
		}
		if size.Rows == lastRows && size.Cols == lastCols {
			return
		}
		lastRows, lastCols = size.Rows, size.Cols
		_ = send(protocol.ResizeMessage{
			Type:     protocol.MessageResize,
			ClientID: opts.ClientID,
			Size:     size,
		})
	}
	sendRedraw := func() {
		sendResize()
		_ = send(protocol.InputMessage{
			Type:     protocol.MessageInput,
			ClientID: opts.ClientID,
			Payload:  []byte{0x0c}, // Ctrl-L redraw
		})
	}
	setRole := func(role protocol.Role) {
		roleMu.Lock()
		currentRole = role
		roleMu.Unlock()
	}
	getRole := func() protocol.Role {
		roleMu.RLock()
		defer roleMu.RUnlock()
		return currentRole
	}

	size, _ := terminalSize()
	req := protocol.AttachRequest{
		Type:        protocol.MessageAttachReq,
		Session:     opts.Session,
		ClientID:    opts.ClientID,
		WantControl: opts.WantControl,
		Force:       opts.Force,
		Size:        size,
	}
	if err := send(req); err != nil {
		return err
	}

	dec := json.NewDecoder(conn)
	var resp protocol.AttachResponse
	if err := dec.Decode(&resp); err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("%s", resp.Message)
	}

	setRole(resp.Role)
	fmt.Fprintf(os.Stderr, "attached to %s as %s (client %s)\n", opts.Session, resp.Role, opts.ClientID)
	fmt.Fprintln(os.Stderr, "controls: Ctrl-G c take control, Ctrl-G r release, Ctrl-G d detach")
	fmt.Fprintln(os.Stderr, "fallback controls: Ctrl-\\ detach, Ctrl-] take control, Ctrl-/ release control")
	if resp.Message != "" {
		fmt.Fprintf(os.Stderr, "remu: %s\n", resp.Message)
	}

	// Leave the shared screen as we found it: the alternative screen restored,
	// the cursor visible again, whatever the child was doing.
	defer func() {
		_, _ = os.Stdout.Write([]byte("\x1b[?1049l\x1b[?25h"))
	}()

	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err == nil {
		defer term.Restore(int(os.Stdin.Fd()), oldState)
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sendResize()
			}
		}
	}()

	go func() {
		buf := make([]byte, 4096)
		prefixPending := false
		flushInput := func(payload []byte) {
			if len(payload) == 0 {
				return
			}
			_ = send(protocol.InputMessage{
				Type:     protocol.MessageInput,
				ClientID: opts.ClientID,
				Payload:  payload,
			})
		}
		handleDetach := func() {
			markDetached()
			fmt.Fprintln(os.Stderr, "detaching")
			_ = send(map[string]any{
				"type": protocol.MessageDetach,
			})
			_ = conn.Close()
		}
		handleAcquire := func() {
			fmt.Fprintln(os.Stderr, "requesting control")
			_ = send(protocol.AcquireRequest{
				Type:     protocol.MessageAcquire,
				Session:  opts.Session,
				ClientID: opts.ClientID,
				Force:    true,
			})
		}
		handleRelease := func() {
			if getRole() == protocol.RoleController {
				fmt.Fprintln(os.Stderr, "releasing control")
			} else {
				fmt.Fprintln(os.Stderr, "requesting release while not controller")
			}
			_ = send(protocol.ReleaseRequest{
				Type:     protocol.MessageRelease,
				Session:  opts.Session,
				ClientID: opts.ClientID,
			})
		}

		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				payload := append([]byte(nil), buf[:n]...)
				normal := make([]byte, 0, len(payload))
				for _, b := range payload {
					if prefixPending {
						prefixPending = false
						switch b {
						case 'c', 'C':
							flushInput(normal)
							normal = normal[:0]
							handleAcquire()
							continue
						case 'r', 'R':
							flushInput(normal)
							normal = normal[:0]
							handleRelease()
							continue
						case 'd', 'D':
							flushInput(normal)
							handleDetach()
							return
						default:
							normal = append(normal, prefixKey, b)
							continue
						}
					}
					switch b {
					case prefixKey:
						prefixPending = true
					case detachKey:
						flushInput(normal)
						handleDetach()
						return
					case acquireKey:
						flushInput(normal)
						normal = normal[:0]
						handleAcquire()
					case releaseKey:
						flushInput(normal)
						normal = normal[:0]
						handleRelease()
					default:
						normal = append(normal, b)
					}
				}
				if prefixPending && len(normal) > 0 {
					flushInput(normal)
					normal = normal[:0]
				}
				flushInput(normal)
			}
			if err != nil {
				_ = conn.Close()
				return
			}
		}
	}()

	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			if err == io.EOF {
				return nil
			}
			if isDetached() || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}

		var probe struct {
			Type protocol.MessageType `json:"type"`
		}
		if err := json.Unmarshal(raw, &probe); err != nil {
			return err
		}

		switch probe.Type {
		case protocol.MessageOutput:
			var msg protocol.OutputMessage
			if err := json.Unmarshal(raw, &msg); err != nil {
				return err
			}
			if _, err := os.Stdout.Write(msg.Payload); err != nil {
				return err
			}
		case protocol.MessageStatusResp:
			var msg protocol.StatusResponse
			if err := json.Unmarshal(raw, &msg); err != nil {
				return err
			}
			nextRole := roleForClient(msg.State, opts.ClientID)
			if nextRole != "" && nextRole != getRole() {
				setRole(nextRole)
				fmt.Fprintf(os.Stderr, "role changed: %s\n", nextRole)
				if nextRole == protocol.RoleController {
					sendRedraw()
				}
			}
			if !msg.State.Running {
				return nil
			}
		case protocol.MessageError:
			var msg protocol.ErrorMessage
			if err := json.Unmarshal(raw, &msg); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "remu: %s\n", msg.Message)
		default:
			return nil
		}
	}
}

func terminalSize() (protocol.Size, error) {
	return CurrentTerminalSize()
}

func roleForClient(state protocol.Status, clientID string) protocol.Role {
	for _, client := range state.Clients {
		if client.ID == clientID {
			return client.Role
		}
	}
	return ""
}
