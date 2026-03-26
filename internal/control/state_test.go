package control

import (
	"testing"

	"github.com/esar/tools/go/ptyshare/internal/protocol"
)

func TestReleaseReturnsControlToPreviousController(t *testing.T) {
	state := NewSessionState("test")
	state = AttachClient(state, ClientState{ID: "human"})
	state = AttachClient(state, ClientState{ID: "agent"})

	next, err := Acquire(state, "agent", true)
	if err != nil {
		t.Fatalf("acquire agent: %v", err)
	}
	if next.ControllerClientID != "agent" {
		t.Fatalf("controller after acquire = %q, want agent", next.ControllerClientID)
	}

	next, err = Release(next, "agent")
	if err != nil {
		t.Fatalf("release agent: %v", err)
	}
	if next.ControllerClientID != "human" {
		t.Fatalf("controller after release = %q, want human", next.ControllerClientID)
	}
	if got := next.Clients["human"].Role; got != protocol.RoleController {
		t.Fatalf("human role after release = %q, want controller", got)
	}
	if got := next.Clients["agent"].Role; got != protocol.RoleViewer {
		t.Fatalf("agent role after release = %q, want viewer", got)
	}
}

func TestDetachReturnsControlToPreviousController(t *testing.T) {
	state := NewSessionState("test")
	state = AttachClient(state, ClientState{ID: "human"})
	state = AttachClient(state, ClientState{ID: "agent"})

	next, err := Acquire(state, "agent", true)
	if err != nil {
		t.Fatalf("acquire agent: %v", err)
	}

	next = DetachClient(next, "agent")
	if next.ControllerClientID != "human" {
		t.Fatalf("controller after detach = %q, want human", next.ControllerClientID)
	}
	if got := next.Clients["human"].Role; got != protocol.RoleController {
		t.Fatalf("human role after detach = %q, want controller", got)
	}
	if _, ok := next.Clients["agent"]; ok {
		t.Fatal("agent should have been removed from clients after detach")
	}
}
