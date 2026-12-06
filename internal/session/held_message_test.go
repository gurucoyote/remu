package session

import (
	"strings"
	"testing"
)

// The message tells the human which key leaves a held session. Ctrl-] requests
// control; detaching is Ctrl-\.
func TestHeldMessageNamesTheDetachKey(t *testing.T) {
	for _, message := range []string{heldMessage(nil), heldMessage(intPtr(1))} {
		if !strings.Contains(message, `ctrl-\`) {
			t.Fatalf("message %q does not name Ctrl-Backslash", message)
		}
		if strings.Contains(message, "ctrl-]") {
			t.Fatalf("message %q names Ctrl-] (acquire), not the detach key", message)
		}
	}
}

func intPtr(value int) *int { return &value }
