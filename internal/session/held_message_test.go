package session

import (
	"strings"
	"testing"
)

// The message tells the human which key leaves a held session. It must name the
// prefix command, because Ctrl-\ is child input now.
func TestHeldMessageNamesTheDetachCommand(t *testing.T) {
	for _, message := range []string{heldMessage(nil), heldMessage(intPtr(1))} {
		if !strings.Contains(message, "Ctrl-G d") {
			t.Fatalf("message %q does not name the detach command", message)
		}
		if strings.Contains(message, `ctrl-\`) {
			t.Fatalf("message %q names Ctrl-\\, which the child now receives", message)
		}
	}
}

func intPtr(value int) *int { return &value }
