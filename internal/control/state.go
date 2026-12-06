package control

import (
	"errors"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
)

var (
	ErrAlreadyController = errors.New("session already has a controller")
	ErrNotController     = errors.New("client is not the controller")
	ErrUnknownClient     = errors.New("unknown client")
)

type ClientState struct {
	ID         string
	Role       protocol.Role
	AttachedAt time.Time
	Rows       int
	Cols       int
}

type SessionState struct {
	Name               string
	Running            bool
	PID                int
	ControllerClientID string
	LastControllerID   string
	ReturnControllerID string
	Clients            map[string]ClientState
	Rows               int
	Cols               int
	RecordPath         string
	// Recording is the durable recording's live state; the PTY reader checks it
	// before every chunk.
	Recording     bool
	StartedAt     time.Time
	EndedAt       *time.Time
	BytesRecorded int64
	// LastOutputAt is the time the PTY last delivered output. It is independent
	// of the recording, which stops growing once the cap is reached.
	LastOutputAt time.Time
	// ExitCode is set once the child process has been reaped.
	ExitCode *int
	// Held is true when the child ended but the session stays alive on purpose.
	Held bool
	// LastInputFrom and LastInputAt remember who wrote into the PTY last. The
	// terminal itself cannot carry that mark: every byte there is input to the
	// running program.
	LastInputFrom string
	LastInputAt   time.Time
}

func NewSessionState(name string) SessionState {
	return SessionState{
		Name:    name,
		Clients: map[string]ClientState{},
	}
}

func AttachClient(state SessionState, client ClientState) SessionState {
	if state.Clients == nil {
		state.Clients = map[string]ClientState{}
	}
	if state.ControllerClientID == "" {
		client.Role = protocol.RoleController
		state.ControllerClientID = client.ID
	} else {
		client.Role = protocol.RoleViewer
	}
	state.Clients[client.ID] = client
	return state
}

func Acquire(state SessionState, clientID string, force bool) (SessionState, error) {
	client, ok := state.Clients[clientID]
	if !ok {
		return state, ErrUnknownClient
	}
	if state.ControllerClientID != "" && state.ControllerClientID != clientID && !force {
		return state, ErrAlreadyController
	}
	if prevID := state.ControllerClientID; prevID != "" && prevID != clientID {
		prev := state.Clients[prevID]
		prev.Role = protocol.RoleViewer
		state.Clients[prevID] = prev
		state.LastControllerID = prevID
		state.ReturnControllerID = prevID
	}
	client.Role = protocol.RoleController
	state.Clients[clientID] = client
	state.ControllerClientID = clientID
	return state, nil
}

func Release(state SessionState, clientID string) (SessionState, error) {
	if state.ControllerClientID != clientID {
		return state, ErrNotController
	}
	client, ok := state.Clients[clientID]
	if !ok {
		return state, ErrUnknownClient
	}
	client.Role = protocol.RoleViewer
	state.Clients[clientID] = client
	state.LastControllerID = clientID
	if returnID := state.ReturnControllerID; returnID != "" && returnID != clientID {
		if previous, ok := state.Clients[returnID]; ok {
			previous.Role = protocol.RoleController
			state.Clients[returnID] = previous
			state.ControllerClientID = returnID
			state.ReturnControllerID = ""
			return state, nil
		}
	}
	state.ControllerClientID = ""
	state.ReturnControllerID = ""
	return state, nil
}

func DetachClient(state SessionState, clientID string) SessionState {
	if clientID == state.ControllerClientID {
		if client, ok := state.Clients[clientID]; ok {
			client.Role = protocol.RoleViewer
			state.Clients[clientID] = client
		}
		state.LastControllerID = clientID
		if returnID := state.ReturnControllerID; returnID != "" && returnID != clientID {
			if previous, ok := state.Clients[returnID]; ok {
				previous.Role = protocol.RoleController
				state.Clients[returnID] = previous
				state.ControllerClientID = returnID
				state.ReturnControllerID = ""
			} else {
				state.ControllerClientID = ""
				state.ReturnControllerID = ""
			}
		} else {
			state.ControllerClientID = ""
			state.ReturnControllerID = ""
		}
	}
	if clientID == state.ReturnControllerID {
		state.ReturnControllerID = ""
	}
	delete(state.Clients, clientID)
	return state
}
