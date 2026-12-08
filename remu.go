// Package remu is the library face of remu: a harness (lait and others) embeds
// it and offers its agent send/screen/wait as tools, while remu owns the PTY,
// the recording and the daemon. The agent never gets a shell; it gets text in
// and text out.
//
// The daemon runs as a goroutine in the caller's process (library mode), so the
// session ends with the harness. The same binary built on its own still runs a
// real daemon process for the CLI; both stop through the control socket, never
// by signalling a pid that may be the caller's own.
package remu

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

// ErrTimeout is returned by WaitText when the text did not appear in time.
var ErrTimeout = errors.New("remu: text did not appear in time")

// DefaultHistoryLines is the scrollback size the CLI keeps (REMU_HISTORY
// unset). Library callers set Config.HistoryLines explicitly.
const DefaultHistoryLines = 1000

// Config describes one session to start.
type Config struct {
	// Name identifies the session in the cache tree; it follows the same rules
	// as the CLI (one plain name, no slashes).
	Name string
	// Command is the child to run under the PTY, e.g. the akmesh shell:
	// []string{"/path/akmesh-shell", "sh"}.
	Command []string
	// Rows and Cols default to 80x24.
	Rows, Cols int
	// RecordMaxBytes caps one recording run; zero means no cap.
	RecordMaxBytes int64
	// Record turns the durable recording on. It is off by default: the stream
	// holds everything typed, passwords included.
	Record bool
	// HistoryLines is how many lines scrolled off the top the screen model
	// keeps for reading. Zero keeps none; DefaultHistoryLines is what the CLI
	// uses when REMU_HISTORY is unset.
	HistoryLines int
	// CacheHome names the directory below which sessions live. Empty means
	// REMU_CACHE_HOME, then the user cache dir.
	CacheHome string
}

// Session is a running PTY session owned by this process.
type Session struct {
	name  string
	paths session.Paths
	errCh chan error

	stopOnce sync.Once
	stopErr  error
}

// Snapshot is the rendered screen the agent may read.
type Snapshot struct {
	Rows      int    `json:"rows"`
	Cols      int    `json:"cols"`
	CursorRow int    `json:"cursor_row"`
	CursorCol int    `json:"cursor_col"`
	Alternate bool   `json:"alternate"`
	Text      string `json:"text"`
}

// Match is one hit inside the rendered screen, counted in runes like the CLI.
type Match struct {
	Line   int
	Column int
	Text   string
}

// Start runs the daemon in a goroutine and returns once its socket answers.
func Start(cfg Config) (*Session, error) {
	if strings.TrimSpace(cfg.Name) == "" {
		return nil, errors.New("remu: session name is required")
	}
	if len(cfg.Command) == 0 {
		return nil, errors.New("remu: command is required")
	}
	if cfg.CacheHome != "" {
		// Paths resolve from the environment once per process; a harness sets
		// this before it starts its first session.
		if err := os.Setenv("REMU_CACHE_HOME", cfg.CacheHome); err != nil {
			return nil, err
		}
	}
	paths, err := session.ResolvePaths(cfg.Name)
	if err != nil {
		return nil, err
	}
	if running, err := session.SessionRunning(paths, cfg.Name); err == nil && running {
		return nil, fmt.Errorf("remu: session %q is already running", cfg.Name)
	}
	rows, cols := cfg.Rows, cfg.Cols
	if rows <= 0 {
		rows = 24
	}
	if cols <= 0 {
		cols = 80
	}
	s := &Session{name: cfg.Name, paths: paths, errCh: make(chan error, 1)}
	startedAt := time.Now()
	go func() {
		s.errCh <- session.RunDaemon(session.Config{
			Name:           cfg.Name,
			Command:        cfg.Command,
			Rows:           rows,
			Cols:           cols,
			NoPrompt:       true,
			RecordMaxBytes: cfg.RecordMaxBytes,
			Record:         cfg.Record,
			HistoryLines:   cfg.HistoryLines,
		})
	}()
	if err := session.WaitForControlSocket(paths.SocketPath, startedAt, 5*time.Second); err != nil {
		_ = session.StopSession(paths, cfg.Name, time.Second)
		return nil, err
	}
	return s, nil
}

// Name is the session name.
func (s *Session) Name() string { return s.name }

// Send types text into the session and presses Enter. Input from the library is
// marked "agent" so the recording says who typed.
func (s *Session) Send(text string) error {
	_, err := session.SendInputFrom(s.paths, s.name, []byte(text+"\r"), false, "agent")
	return err
}

// SendKeys sends raw bytes, for control characters and special keys.
func (s *Session) SendKeys(keys []byte) error {
	_, err := session.SendInputFrom(s.paths, s.name, keys, false, "agent")
	return err
}

// Screen returns the rendered screen as the daemon sees it.
func (s *Session) Screen() (Snapshot, error) {
	snap, err := session.QueryScreen(s.paths, s.name)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{
		Rows:      snap.Rows,
		Cols:      snap.Cols,
		CursorRow: snap.CursorRow,
		CursorCol: snap.CursorCol,
		Alternate: snap.Alternate,
		Text:      snap.Text,
	}, nil
}

// Status returns the live session state.
func (s *Session) Status() (protocol.Status, error) {
	return session.QueryStatus(s.paths, s.name)
}

// WaitText polls the screen until text appears (case-insensitive), the timeout
// passes, or ctx ends. It is the library twin of "remu wait --text".
func (s *Session) WaitText(ctx context.Context, text string, timeout time.Duration) (Match, error) {
	if text == "" {
		return Match{}, errors.New("remu: text to wait for is empty")
	}
	needle := strings.ToLower(text)
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	for {
		snap, err := s.Screen()
		if err == nil {
			for i, line := range strings.Split(snap.Text, "\n") {
				if idx := strings.Index(strings.ToLower(line), needle); idx >= 0 {
					return Match{Line: i + 1, Column: len([]rune(line[:idx])) + 1, Text: line}, nil
				}
			}
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return Match{}, ErrTimeout
		}
		select {
		case <-ctx.Done():
			return Match{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Stop ends the session through the control socket and waits for the daemon to
// go away. It is safe in library mode, where a signal would hit the harness.
func (s *Session) Stop() error {
	s.stopOnce.Do(func() { s.stopErr = s.stop() })
	return s.stopErr
}

func (s *Session) stop() error {
	stopErr := session.StopSession(s.paths, s.name, 3*time.Second)
	select {
	case err := <-s.errCh:
		if err != nil && stopErr == nil {
			return err
		}
	case <-time.After(5 * time.Second):
		if stopErr == nil {
			return errors.New("remu: daemon did not return after stop")
		}
	}
	return stopErr
}

// Wait blocks until the child ends and the daemon returns, and reports its
// error. The session is over afterwards; use Stop to end it early.
func (s *Session) Wait() error {
	return <-s.errCh
}
