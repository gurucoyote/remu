package session

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// ptyAttach drives AttachInteractive through a real terminal pair, so the bytes
// a human would type take the same path they do in the CLI.
type ptyAttach struct {
	master *os.File
	done   chan error
	out    bytes.Buffer
}

func startPTYAttach(t *testing.T, td *testDaemon, clientID string, opts AttachOptions) *ptyAttach {
	t.Helper()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatalf("pty.Open: %v", err)
	}
	t.Cleanup(func() {
		_ = master.Close()
		_ = slave.Close()
	})

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	done := make(chan error, 1)
	go func() {
		done <- AttachInteractive(ctx, td.paths, AttachOptions{
			Session:     td.name,
			ClientID:    clientID,
			WantControl: true,
			Stdin:       slave,
			Stdout:      slave,
			Prefix:      opts.Prefix,
			ClassicKeys: opts.ClassicKeys,
		})
	}()
	pa := &ptyAttach{master: master, done: done}
	// Bytes typed before the client is in raw mode would wait for a newline in
	// canonical mode, so wait until the daemon knows the client.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state, err := QueryStatus(td.paths, td.name)
		if err == nil {
			for _, client := range state.Clients {
				if client.ID == clientID {
					return pa
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("client %s never appeared in the session", clientID)
	return nil
}
func (pa *ptyAttach) readFor(t *testing.T, want string, timeout time.Duration) bool {
	t.Helper()
	buf := make([]byte, 4096)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(pa.out.String(), want) {
			return true
		}
		_ = pa.master.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		n, err := pa.master.Read(buf)
		if n > 0 {
			pa.out.Write(buf[:n])
			continue
		}
		if err != nil {
			if os.IsTimeout(err) {
				continue
			}
			return strings.Contains(pa.out.String(), want)
		}
	}
	return strings.Contains(pa.out.String(), want)
}

func (pa *ptyAttach) waitFor(t *testing.T, want string, timeout time.Duration) {
	t.Helper()
	if !pa.readFor(t, want, timeout) {
		t.Fatalf("output %q never contained %q", pa.out.String(), want)
	}
}

func (pa *ptyAttach) send(t *testing.T, payload ...byte) {
	t.Helper()
	if _, err := pa.master.Write(payload); err != nil {
		t.Fatalf("write to pty: %v", err)
	}
}

func (pa *ptyAttach) waitDone(t *testing.T, timeout time.Duration) error {
	t.Helper()
	select {
	case err := <-pa.done:
		return err
	case <-time.After(timeout):
		t.Fatalf("attach did not return within %s", timeout)
		return nil
	}
}

// TestIntegrationAttachLetsControlKeysThrough is the PTY proof of remu-xh1.2:
// Ctrl-] and Ctrl-\ reach the child, while the prefix command stays local.
func TestIntegrationAttachLetsControlKeysThrough(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "cat")

	// Ctrl-\ is SIGQUIT on the child's terminal, so the child has to ignore it
	// for the byte to be observable; the point is that the client forwards it
	// instead of detaching.
	td := startTestDaemon(t, uniqueTestSessionName("keys-int"), []string{"/bin/sh", "-c", "trap '' QUIT; exec cat -v"}, true)

	pa := startPTYAttach(t, td, "pty-keys", AttachOptions{})
	// The repaint settles the attach; after that every byte belongs to cat -v.
	pa.send(t, []byte("x")...)
	pa.waitFor(t, "x", 3*time.Second)

	pa.send(t, 0x1d) // Ctrl-] must reach cat -v as ^]
	pa.waitFor(t, "^]", 3*time.Second)

	pa.send(t, 0x1c) // Ctrl-\ must reach cat -v as ^\
	pa.waitFor(t, `^\`, 3*time.Second)

	pa.send(t, 0x07, 'd') // the prefix command belongs to the client
	if err := pa.waitDone(t, 3*time.Second); err != nil {
		t.Fatalf("attach returned %v, want nil after detach", err)
	}
	if state, err := QueryStatus(td.paths, td.name); err != nil || !state.Running {
		t.Fatalf("session after detach: running=%v err=%v", state.Running, err)
	}
}

// With --classic-keys the old bindings win and the child sees nothing.
func TestIntegrationAttachClassicKeysStayLocal(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "cat")

	td := startTestDaemon(t, uniqueTestSessionName("keys-classic"), []string{"cat", "-v"}, true)

	pa := startPTYAttach(t, td, "pty-classic", AttachOptions{ClassicKeys: true})
	pa.send(t, []byte("y")...)
	pa.waitFor(t, "y", 3*time.Second)

	pa.send(t, 0x1c) // classic detach: the client leaves, cat sees nothing
	if err := pa.waitDone(t, 3*time.Second); err != nil {
		t.Fatalf("attach returned %v, want nil after classic detach", err)
	}
	if strings.Contains(pa.out.String(), `^\`) {
		t.Fatalf("output %q contains Ctrl-\\, which classic mode must keep local", pa.out.String())
	}
}

// A custom prefix moves the client commands without touching the child's keys.
func TestIntegrationAttachCustomPrefix(t *testing.T) {
	setTempCacheHome(t)
	requireCommand(t, "cat")

	td := startTestDaemon(t, uniqueTestSessionName("keys-prefix"), []string{"cat", "-v"}, true)

	pa := startPTYAttach(t, td, "pty-prefix", AttachOptions{Prefix: 0x01}) // Ctrl-A
	pa.send(t, []byte("z")...)
	pa.waitFor(t, "z", 3*time.Second)

	// Ctrl-G is plain input now, so cat -v must print ^G for it.
	pa.send(t, 0x07, 'd')
	pa.waitFor(t, "^G", 3*time.Second)
	select {
	case err := <-pa.done:
		t.Fatalf("attach returned (%v) although Ctrl-G is not the prefix any more", err)
	default:
	}

	// Ctrl-A then d is the command.
	pa.send(t, 0x01, 'd')
	if err := pa.waitDone(t, 3*time.Second); err != nil {
		t.Fatalf("attach returned %v, want nil after prefix detach", err)
	}
}
