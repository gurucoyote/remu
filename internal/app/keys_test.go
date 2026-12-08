package app

import (
	"strings"
	"testing"

	"github.com/gurucoyote/remu/internal/session"
)

func TestAttachPrefixFromEnv(t *testing.T) {
	t.Setenv("REMU_PREFIX", "")
	prefix, err := attachPrefix()
	if err != nil {
		t.Fatalf("unset prefix: %v", err)
	}
	if prefix != session.DefaultPrefix {
		t.Fatalf("unset prefix = %#x, want the default", prefix)
	}

	t.Setenv("REMU_PREFIX", "C-a")
	prefix, err = attachPrefix()
	if err != nil {
		t.Fatalf("C-a: %v", err)
	}
	if prefix != 0x01 {
		t.Fatalf("C-a = %#x, want 0x01", prefix)
	}

	t.Setenv("REMU_PREFIX", "Strg-a")
	_, err = attachPrefix()
	if err == nil {
		t.Fatal("a broken REMU_PREFIX was accepted")
	}
	if !strings.Contains(err.Error(), "REMU_PREFIX") {
		t.Fatalf("error %q does not name REMU_PREFIX", err)
	}
}

// The classic keys are opt-in and belong to attach and new, not to a config
// file or a third environment variable.
func TestClassicKeysAreAFlag(t *testing.T) {
	for _, verb := range []string{"attach", "new"} {
		out, code := runRoot(t, verb, "--help")
		if code != 0 {
			t.Fatalf("%s --help: code %d", verb, code)
		}
		if !strings.Contains(out, "--classic-keys") {
			t.Fatalf("%s --help does not mention --classic-keys:\n%s", verb, out)
		}
	}
}
