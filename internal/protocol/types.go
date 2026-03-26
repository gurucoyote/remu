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
	MessageError      MessageType = "error"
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

type ScreenRequest struct {
	Type    MessageType `json:"type"`
	Session string      `json:"session"`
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
}

type ErrorMessage struct {
	Type    MessageType `json:"type"`
	Message string      `json:"message"`
}

type ClientStatus struct {
	ID         string    `json:"id"`
	Role       Role      `json:"role"`
	AttachedAt time.Time `json:"attached_at"`
	Rows       int       `json:"rows"`
	Cols       int       `json:"cols"`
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
	StartedAt          time.Time      `json:"started_at"`
	EndedAt            *time.Time     `json:"ended_at,omitempty"`
	BytesRecorded      int64          `json:"bytes_recorded"`
	Command            []string       `json:"command,omitempty"`
}
