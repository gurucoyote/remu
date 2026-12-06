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
	// EventRecordOff marks the moment recording was switched off; EventRecordOn
	// carries in Bytes how many bytes were never recorded in between.
	EventRecordOff EventType = "record_off"
	EventRecordOn  EventType = "record_on"
)

// RecordEvent is one line of the session event file: output bytes with the
// time they arrived, geometry changes, and the child's exit code. It is the
// second truth next to the raw byte stream, not a replacement for it.
type RecordEvent struct {
	Type      EventType `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	// Payload is how output events were stored before offsets existed. New
	// recordings carry Offset and Length instead, which keeps the event file
	// small; LoadOutputPayloads fills Payload from the raw stream for both
	// shapes, so readers never care which one they got.
	Payload []byte `json:"payload,omitempty"`
	Offset  *int64 `json:"offset,omitempty"`
	Length  int    `json:"length,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	Cols    int    `json:"cols,omitempty"`
	Code    *int   `json:"code,omitempty"`
	From    string `json:"from,omitempty"`
	Bytes   int    `json:"bytes,omitempty"`
	Limit   int64  `json:"limit,omitempty"`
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

// LoadOutputPayloads fills the Payload of every output event that was stored as
// an offset into the raw recording. Events written in the older inline shape
// keep their payload; an offset that points past the file is an error, because
// a silently short screen would look like the program printed less.
func LoadOutputPayloads(events []RecordEvent, recordPath string) error {
	needsStream := false
	for _, ev := range events {
		if ev.Type == EventOutput && len(ev.Payload) == 0 && ev.Length > 0 && ev.Offset != nil {
			needsStream = true
			break
		}
	}
	if !needsStream {
		return nil
	}
	data, err := os.ReadFile(recordPath)
	if err != nil {
		return fmt.Errorf("read recording for output events: %w", err)
	}
	for i := range events {
		ev := &events[i]
		if ev.Type != EventOutput || len(ev.Payload) > 0 || ev.Length <= 0 || ev.Offset == nil {
			continue
		}
		offset := *ev.Offset
		if offset < 0 || offset+int64(ev.Length) > int64(len(data)) {
			return fmt.Errorf("output event at offset %d with length %d points past the %d byte recording",
				offset, ev.Length, len(data))
		}
		ev.Payload = append([]byte(nil), data[offset:offset+int64(ev.Length)]...)
	}
	return nil
}

// ReadEventsWithOutput is ReadEvents plus LoadOutputPayloads: the reader a
// replay or a screen rebuild wants.
func ReadEventsWithOutput(eventsPath, recordPath string) ([]RecordEvent, error) {
	events, err := ReadEvents(eventsPath)
	if err != nil {
		return nil, err
	}
	if err := LoadOutputPayloads(events, recordPath); err != nil {
		return nil, err
	}
	return events, nil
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
