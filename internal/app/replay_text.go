package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
	"github.com/gurucoyote/remu/internal/stream"
)

// textLog writes recorded output as readable text. Escape sequences and other
// control bytes drop out, so a coloured TUI leaves words instead of noise; a
// carriage return never starts a line, because progress bars would turn one
// screen into hundreds.
type textLog struct {
	out       io.Writer
	stamp     bool
	state     int
	carry     []byte
	pendingCR bool
	timestamp time.Time
}

const (
	textGround = iota
	textEsc
	textCSI
	textOSC
	textOSCEsc
)

func (l *textLog) Write(payload []byte, at time.Time) error {
	if l.stamp {
		l.timestamp = at
	}
	for _, b := range payload {
		if err := l.consume(b); err != nil {
			return err
		}
	}
	return nil
}

func (l *textLog) consume(b byte) error {
	switch l.state {
	case textEsc:
		switch b {
		case '[':
			l.state = textCSI
		case ']':
			l.state = textOSC
		default:
			// Two-byte escapes such as ESC ( B.
			l.state = textGround
		}
		return nil
	case textCSI:
		if b >= 0x40 && b <= 0x7e {
			l.state = textGround
		}
		return nil
	case textOSC:
		if b == 0x07 {
			l.state = textGround
		} else if b == 0x1b {
			l.state = textOSCEsc
		}
		return nil
	case textOSCEsc:
		l.state = textGround
		return nil
	}

	if l.pendingCR {
		l.pendingCR = false
		if b == '\n' {
			return l.emit()
		}
		// Anything else after a carriage return rewrites the line.
		l.carry = l.carry[:0]
	}

	switch {
	case b == 0x1b:
		l.state = textEsc
		return nil
	case b == '\n':
		l.pendingCR = false
		return l.emit()
	case b == '	':
		l.carry = append(l.carry, b)
		return nil
	case b == '\r':
		// A carriage return starts the line again, the way a terminal does, so
		// a progress bar leaves its last state instead of every state. \r\n is
		// a line break, not a rewrite, and is decided by the next byte.
		l.pendingCR = true
		return nil
	case b == 0x7f || b < 0x20:
		// Backspaces and the rest have no place in a text log.
		return nil
	default:
		l.carry = append(l.carry, b)
		return nil
	}
}

func (l *textLog) emit() error {
	line := bytes.TrimRight(l.carry, " \t")
	l.carry = l.carry[:0]
	if l.stamp {
		if _, err := fmt.Fprintf(l.out, "%s ", l.timestamp.Format("15:04:05")); err != nil {
			return err
		}
	}
	if _, err := l.out.Write(line); err != nil {
		return err
	}
	_, err := io.WriteString(l.out, "\n")
	return err
}

// Flush writes a last line that the recording left without a newline, the way a
// prompt does.
func (l *textLog) Flush() error {
	if len(l.carry) == 0 {
		return nil
	}
	return l.emit()
}

// replayText prints the recorded output as text. It reads events.jsonl together
// with the raw stream, so the text and the timestamps come from the same bytes
// the session wrote; without events it still prints the stream and says that the
// timestamps are missing.
func replayText(cmd *cobra.Command, paths session.Paths, sessionName string, timestamps bool) error {
	events, err := stream.ReadEventsWithOutput(paths.EventsPath, paths.RecordPath)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	log := &textLog{out: out, stamp: timestamps}

	if len(events) == 0 {
		raw, err := os.ReadFile(paths.RecordPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("%w: session %q has no recording at %s; it was started without --record, or the folder was removed", session.ErrSessionNotRunning, sessionName, paths.RecordPath)
			}
			return err
		}
		if timestamps {
			if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "remu: the recording has no events, so the text has no timestamps"); err != nil {
				return err
			}
		}
		if err := log.Write(raw, time.Time{}); err != nil {
			return err
		}
		return log.Flush()
	}

	for _, ev := range events {
		if ev.Type != stream.EventOutput || len(ev.Payload) == 0 {
			continue
		}
		if err := log.Write(ev.Payload, ev.Timestamp); err != nil {
			return err
		}
	}
	return log.Flush()
}
