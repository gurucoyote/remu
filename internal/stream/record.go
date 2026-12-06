package stream

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"
)

type EventType string

const (
	EventOutput EventType = "output"
	EventResize EventType = "resize"
	EventExit   EventType = "exit"
	// EventInput marks a write into the PTY. It carries who typed and how many
	// bytes, never the bytes: input can hold passwords.
	EventInput EventType = "input"
	// EventRecordCap marks the point where the recording hit its size limit.
	// Live output after it is not in the file, and a replay must say so instead
	// of pretending the screen ended there.
	EventRecordCap EventType = "record_cap"
)

// RecordEvent is one line of the session event file: output bytes with the
// time they arrived, geometry changes, and the child's exit code. It is the
// second truth next to the raw byte stream, not a replacement for it.
type RecordEvent struct {
	Type      EventType `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Payload   []byte    `json:"payload,omitempty"`
	Rows      int       `json:"rows,omitempty"`
	Cols      int       `json:"cols,omitempty"`
	Code      *int      `json:"code,omitempty"`
	From      string    `json:"from,omitempty"`
	Bytes     int       `json:"bytes,omitempty"`
	Limit     int64     `json:"limit,omitempty"`
}

func WriteEvent(w io.Writer, ev RecordEvent) error {
	data, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}

func OpenEventFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// ReadEvents loads a whole event file. A missing file yields no events and no
// error so callers can fall back to the raw stream.
func ReadEvents(path string) ([]RecordEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var events []RecordEvent
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev RecordEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return nil, fmt.Errorf("parse event line: %w", err)
		}
		events = append(events, ev)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return events, nil
}
