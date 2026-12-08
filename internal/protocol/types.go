package protocol

import "time"

type Role string

const (
	RoleViewer     Role = "viewer"
	RoleController Role = "controller"
)

type MessageType string

const (
	MessageAttachReq  MessageType = "attach_req"
	MessageAttachResp MessageType = "attach_resp"
	MessageDetach     MessageType = "detach"
	MessageDetachReq  MessageType = "detach_req"
	MessageStatusReq  MessageType = "status_req"
	MessageStatusResp MessageType = "status_resp"
	MessageAcquire    MessageType = "acquire"
	MessageRelease    MessageType = "release"
	MessageResize     MessageType = "resize"
	MessageInput      MessageType = "input"
	MessageOutput     MessageType = "output"
	MessageScreenReq  MessageType = "screen_req"
	MessageScreenResp MessageType = "screen_resp"
	MessageStyledReq  MessageType = "styled_req"
	MessageStyledResp MessageType = "styled_resp"
	MessageStopReq    MessageType = "stop_req"
	MessageStopResp   MessageType = "stop_resp"
	MessageSend       MessageType = "send"
	MessageSendResp   MessageType = "send_resp"
	// MessageRecordReq switches the durable recording on or off at runtime. It
	// exists because a capture nobody asked for is a transcript of everything
	// typed, passwords included.
	MessageRecordReq  MessageType = "record_req"
	MessageRecordResp MessageType = "record_resp"
	MessageError      MessageType = "error"
)

// Error codes carried in ErrorMessage.Code. Clients map them to exit codes.
const (
	CodeSessionStopped     = "session_stopped"
	CodeControllerConflict = "controller_conflict"
)

type Size struct {
	Rows int `json:"rows"`
	Cols int `json:"cols"`
}

type AttachRequest struct {
	Type        MessageType `json:"type"`
	Session     string      `json:"session"`
	ClientID    string      `json:"client_id"`
	WantControl bool        `json:"want_control"`
	Force       bool        `json:"force"`
	Size        Size        `json:"size"`
}

type AttachResponse struct {
	Type    MessageType `json:"type"`
	OK      bool        `json:"ok"`
	Message string      `json:"message,omitempty"`
	Role    Role        `json:"role"`
	State   Status      `json:"state"`
}

type StatusRequest struct {
	Type    MessageType `json:"type"`
	Session string      `json:"session"`
}

type DetachRequest struct {
	Type     MessageType `json:"type"`
	Session  string      `json:"session"`
	ClientID string      `json:"client_id"`
}

type StatusResponse struct {
	Type    MessageType `json:"type"`
	OK      bool        `json:"ok"`
	Message string      `json:"message,omitempty"`
	State   Status      `json:"state"`
}

type AcquireRequest struct {
	Type     MessageType `json:"type"`
	Session  string      `json:"session"`
	ClientID string      `json:"client_id"`
	Force    bool        `json:"force"`
}

type ReleaseRequest struct {
	Type     MessageType `json:"type"`
	Session  string      `json:"session"`
	ClientID string      `json:"client_id"`
}

type ResizeMessage struct {
	Type     MessageType `json:"type"`
	ClientID string      `json:"client_id"`
	Size     Size        `json:"size"`
}

type InputMessage struct {
	Type     MessageType `json:"type"`
	ClientID string      `json:"client_id"`
	Payload  []byte      `json:"payload"`
}

type OutputMessage struct {
	Type    MessageType `json:"type"`
	Payload []byte      `json:"payload"`
}

// StopRequest asks the daemon to end the session: it kills the child group and
// shuts itself down. A signal cannot do that for a daemon that runs inside the
// caller's process, because its pid is the caller's pid.
type StopRequest struct {
	Type    MessageType `json:"type"`
	Session string      `json:"session"`
}

type StopResponse struct {
	Type    MessageType `json:"type"`
	OK      bool        `json:"ok"`
	Message string      `json:"message,omitempty"`
}

// RecordRequest turns the recording on or off. The answer carries the state
// after the switch, so a client never has to guess.
type RecordRequest struct {
	Type    MessageType `json:"type"`
	Session string      `json:"session"`
	On      bool        `json:"on"`
}

type RecordResponse struct {
	Type          MessageType `json:"type"`
	OK            bool        `json:"ok"`
	Message       string      `json:"message,omitempty"`
	Recording     bool        `json:"recording"`
	BytesRecorded int64       `json:"bytes_recorded"`
}

type ScreenRequest struct {
	Type    MessageType `json:"type"`
	Session string      `json:"session"`
	// History asks for that many scrolled-off lines above the visible screen.
	// Zero asks for the screen alone, which is what every older client did.
	History int `json:"history,omitempty"`
}

type ScreenSnapshot struct {
	Rows      int       `json:"rows"`
	Cols      int       `json:"cols"`
	CursorRow int       `json:"cursor_row"`
	CursorCol int       `json:"cursor_col"`
	Alternate bool      `json:"alternate"`
	Text      string    `json:"text"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ScreenResponse struct {
	Type     MessageType    `json:"type"`
	OK       bool           `json:"ok"`
	Message  string         `json:"message,omitempty"`
	Snapshot ScreenSnapshot `json:"snapshot"`
	// History is the scrolled-off text above the screen, oldest first. It is
	// only filled when the request asked for it.
	History []string `json:"history,omitempty"`
}

// StyledRequest asks for the screen with per-span attributes.
type StyledRequest struct {
	Type    MessageType `json:"type"`
	Session string      `json:"session"`
}

type StyledSpan struct {
	Row           int    `json:"row"`
	Col           int    `json:"col"`
	Text          string `json:"text"`
	Fg            string `json:"fg,omitempty"`
	Bg            string `json:"bg,omitempty"`
	Bold          bool   `json:"bold,omitempty"`
	Dim           bool   `json:"dim,omitempty"`
	Italic        bool   `json:"italic,omitempty"`
	Reverse       bool   `json:"reverse,omitempty"`
	Strikethrough bool   `json:"strikethrough,omitempty"`
	Underline     string `json:"underline,omitempty"`
	Link          string `json:"link,omitempty"`
}

// StyledScreen is the versioned screen schema from planning/screen-json-v1.md.
type StyledScreen struct {
	Version   int          `json:"version"`
	Rows      int          `json:"rows"`
	Cols      int          `json:"cols"`
	CursorRow int          `json:"cursor_row"`
	CursorCol int          `json:"cursor_col"`
	Alternate bool         `json:"alternate"`
	Text      string       `json:"text"`
	Spans     []StyledSpan `json:"spans"`
	UpdatedAt time.Time    `json:"updated_at"`
}

type StyledResponse struct {
	Type    MessageType  `json:"type"`
	OK      bool         `json:"ok"`
	Message string       `json:"message,omitempty"`
	Screen  StyledScreen `json:"screen"`
}

type SendRequest struct {
	Type    MessageType `json:"type"`
	Session string      `json:"session"`
	Payload []byte      `json:"payload"`
	Force   bool        `json:"force"`
	// From names who typed: cli, agent, tmux. It is recorded as a mark, never
	// shown to the running program.
	From string `json:"from,omitempty"`
}

type SendResponse struct {
	Type    MessageType `json:"type"`
	OK      bool        `json:"ok"`
	Message string      `json:"message,omitempty"`
	Bytes   int         `json:"bytes"`
}

type ErrorMessage struct {
	Type    MessageType `json:"type"`
	Code    string      `json:"code,omitempty"`
	Message string      `json:"message"`
}

type ClientStatus struct {
	ID         string    `json:"id"`
	Role       Role      `json:"role"`
	AttachedAt time.Time `json:"attached_at"`
	Rows       int       `json:"rows"`
	Cols       int       `json:"cols"`
}

// SessionInfoVersion is the schema version of SessionInfo and SessionList.
const SessionInfoVersion = 1

// SessionInfo is the versioned session summary that `status --json`,
// `list --json` and `current --json` print. Schema: planning/agent-json-v1.md.
type SessionInfo struct {
	// DaemonGone marks metadata left behind by a daemon that no longer runs.
	// Running is false in that case: the session cannot answer any more.
	DaemonGone    bool       `json:"daemon_gone,omitempty"`
	Version       int        `json:"version"`
	Session       string     `json:"session"`
	Running       bool       `json:"running"`
	Held          bool       `json:"held,omitempty"`
	PID           int        `json:"pid"`
	Rows          int        `json:"rows"`
	Cols          int        `json:"cols"`
	Controller    string     `json:"controller,omitempty"`
	Clients       []string   `json:"clients,omitempty"`
	Command       []string   `json:"command,omitempty"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	ExitCode      *int       `json:"exit_code,omitempty"`
	BytesRecorded int64      `json:"bytes_recorded"`
	// Recording says whether durable bytes are being written right now. It is
	// false for a session started without --record.
	Recording    bool      `json:"recording"`
	LastOutputAt time.Time `json:"last_output_at,omitempty"`
	RecordPath   string    `json:"record_path,omitempty"`
	// LastInputFrom and LastInputAt mark the last write into the PTY.
	LastInputFrom string     `json:"last_input_from,omitempty"`
	LastInputAt   *time.Time `json:"last_input_at,omitempty"`
}

// SessionList is what `list --json` prints.
type SessionList struct {
	Version  int           `json:"version"`
	Sessions []SessionInfo `json:"sessions"`
}

type Status struct {
	Name               string         `json:"name"`
	Running            bool           `json:"running"`
	PID                int            `json:"pid"`
	ControllerClientID string         `json:"controller_client_id,omitempty"`
	LastControllerID   string         `json:"last_controller_id,omitempty"`
	Clients            []ClientStatus `json:"clients,omitempty"`
	Rows               int            `json:"rows"`
	Cols               int            `json:"cols"`
	RecordPath         string         `json:"record_path"`
	// Recording is the live state of the durable recording; it changes when a
	// client sends record_req.
	Recording     bool       `json:"recording"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	BytesRecorded int64      `json:"bytes_recorded"`
	LastOutputAt  time.Time  `json:"last_output_at,omitempty"`
	Command       []string   `json:"command,omitempty"`
	ExitCode      *int       `json:"exit_code,omitempty"`
	// Held marks a session whose child exited while the daemon stays alive.
	Held bool `json:"held,omitempty"`
	// LastInputFrom and LastInputAt mark the last write into the PTY, so a
	// session shows whether a human or an agent typed last.
	LastInputFrom string     `json:"last_input_from,omitempty"`
	LastInputAt   *time.Time `json:"last_input_at,omitempty"`
}
