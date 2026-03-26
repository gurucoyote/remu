package stream

import "time"

type EventType string

const (
	EventOutput EventType = "output"
	EventResize EventType = "resize"
)

type RecordEvent struct {
	Type      EventType `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Payload   []byte    `json:"payload,omitempty"`
	Rows      int       `json:"rows,omitempty"`
	Cols      int       `json:"cols,omitempty"`
}
