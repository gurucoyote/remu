package session

import (
	"fmt"
	"strings"
)

// DefaultPrefix is Ctrl-G, the key that starts a remu command inside an
// attached terminal. screen uses Ctrl-A; REMU_PREFIX changes it.
const DefaultPrefix = 0x07

// The old single-key bindings. They are no longer read by default: Ctrl-\ sends
// SIGQUIT, Ctrl-] is vim's tag jump and Ctrl-/ is undo in some programs, so the
// child has to see them. --classic-keys brings them back.
const (
	classicDetachKey  = 0x1c // Ctrl-\
	classicAcquireKey = 0x1d // Ctrl-]
	classicReleaseKey = 0x1f // Ctrl-/
)

// ParsePrefix reads a prefix spelling such as "C-a" or "C-g". Only letters are
// accepted: a printable key as prefix would make ordinary typing dangerous, and
// Ctrl-S/Ctrl-Q (flow control) and Ctrl-C (interrupt) are not sensible commands.
func ParsePrefix(value string) (byte, error) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if len(trimmed) != 3 || trimmed[0] != 'c' || trimmed[1] != '-' {
		return 0, fmt.Errorf("prefix %q is not of the form C-x", value)
	}
	c := trimmed[2]
	if c < 'a' || c > 'z' {
		return 0, fmt.Errorf("prefix %q must be C- followed by a letter, such as C-a", value)
	}
	return c - 'a' + 1, nil
}

// PrefixName spells a prefix byte back for the controls hint, e.g. "Ctrl-G".
func PrefixName(prefix byte) string {
	if prefix >= 1 && prefix <= 26 {
		return fmt.Sprintf("Ctrl-%c", 'A'+prefix-1)
	}
	return fmt.Sprintf("0x%02x", prefix)
}

// attachAction is what one key sequence asks the client to do with the session.
type attachAction int

const (
	actionNone attachAction = iota
	actionAcquire
	actionRelease
	actionDetach
)

// keyStep is one piece of stdin: bytes for the child, or a client action.
type keyStep struct {
	Input  []byte
	Action attachAction
}

// keyFilter turns the attached terminal's bytes into child input plus client
// actions. It is stateful because a prefix key can end one read and be
// followed by its command byte in the next.
type keyFilter struct {
	prefix  byte
	classic bool
	pending bool
}

func newKeyFilter(prefix byte, classic bool) *keyFilter {
	if prefix == 0 {
		prefix = DefaultPrefix
	}
	return &keyFilter{prefix: prefix, classic: classic}
}

// Process splits one stdin chunk. Everything the filter does not claim goes to
// the child unchanged, including the prefix when it is not followed by a
// command letter.
func (f *keyFilter) Process(chunk []byte) []keyStep {
	var steps []keyStep
	var input []byte

	flush := func() {
		if len(input) > 0 {
			steps = append(steps, keyStep{Input: input})
			input = nil
		}
	}
	act := func(a attachAction) {
		flush()
		steps = append(steps, keyStep{Action: a})
	}

	for _, b := range chunk {
		if f.pending {
			f.pending = false
			switch b {
			case 'c', 'C':
				act(actionAcquire)
			case 'r', 'R':
				act(actionRelease)
			case 'd', 'D':
				act(actionDetach)
			default:
				input = append(input, f.prefix, b)
			}
			continue
		}
		if f.classic {
			switch b {
			case classicDetachKey:
				act(actionDetach)
				continue
			case classicAcquireKey:
				act(actionAcquire)
				continue
			case classicReleaseKey:
				act(actionRelease)
				continue
			}
		}
		if b == f.prefix {
			f.pending = true
			continue
		}
		input = append(input, b)
	}
	flush()
	return steps
}
