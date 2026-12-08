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

type AttachOptions struct {
	Session     string
	ClientID    string
	WantControl bool
	Force       bool
	// Prefix starts a remu command; zero means DefaultPrefix (Ctrl-G).
	Prefix byte
	// ClassicKeys restores the single-key bindings Ctrl-\, Ctrl-] and Ctrl-/,
	// which the child otherwise receives.
	ClassicKeys bool
	// Stdin and Stdout default to the process's own streams. Tests pass a PTY
	// here, so attach can be driven without the real terminal.
	Stdin  *os.File
	Stdout io.Writer
}

func AttachInteractive(ctx context.Context, paths Paths, opts AttachOptions) error {
	stdin := opts.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}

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
	prefix := opts.Prefix
	if prefix == 0 {
		prefix = DefaultPrefix
	}
	prefixName := PrefixName(prefix)
	fmt.Fprintf(os.Stderr, "attached to %s as %s (client %s)\n", opts.Session, resp.Role, opts.ClientID)
	fmt.Fprintf(os.Stderr, "%s c take control, %s r release, %s d detach (REMU_PREFIX changes the prefix)\n", prefixName, prefixName, prefixName)
	if opts.ClassicKeys {
		fmt.Fprintln(os.Stderr, "classic keys on: Ctrl-\\ detach, Ctrl-] take control, Ctrl-/ release control")
	}
	if resp.Message != "" {
		fmt.Fprintf(os.Stderr, "remu: %s\n", resp.Message)
	}

	// Leave the shared screen as we found it: the alternative screen restored,
	// the cursor visible again, whatever the child was doing.
	defer func() {
		_, _ = stdout.Write([]byte("\x1b[?1049l\x1b[?25h"))
	}()

	oldState, err := term.MakeRaw(int(stdin.Fd()))
	if err == nil {
		defer term.Restore(int(stdin.Fd()), oldState)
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
		filter := newKeyFilter(prefix, opts.ClassicKeys)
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
			n, err := stdin.Read(buf)
			if n > 0 {
				for _, step := range filter.Process(buf[:n]) {
					if len(step.Input) > 0 {
						flushInput(step.Input)
					}
					switch step.Action {
					case actionAcquire:
						handleAcquire()
					case actionRelease:
						handleRelease()
					case actionDetach:
						handleDetach()
						return
					}
				}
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
			if _, err := stdout.Write(msg.Payload); err != nil {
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
