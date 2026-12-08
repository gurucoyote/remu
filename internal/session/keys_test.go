package session

import (
	"reflect"
	"testing"
)

func TestParsePrefix(t *testing.T) {
	cases := []struct {
		in      string
		want    byte
		wantErr bool
	}{
		{"C-a", 0x01, false},
		{"c-g", 0x07, false},
		{" C-B ", 0x02, false},
		{"Ctrl-a", 0, true},
		{"C-1", 0, true},
		{"C-[", 0, true},
		{"", 0, true},
		{"x", 0, true},
	}
	for _, c := range cases {
		got, err := ParsePrefix(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("ParsePrefix(%q) = %#x, want an error", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParsePrefix(%q): %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("ParsePrefix(%q) = %#x, want %#x", c.in, got, c.want)
		}
	}
}

func TestPrefixName(t *testing.T) {
	if got := PrefixName(0x07); got != "Ctrl-G" {
		t.Fatalf("PrefixName(0x07) = %q", got)
	}
	if got := PrefixName(DefaultPrefix); got != "Ctrl-G" {
		t.Fatalf("PrefixName(default) = %q", got)
	}
}

type filterResult struct {
	input   string
	actions []attachAction
}

func runFilter(t *testing.T, f *keyFilter, chunks ...[]byte) filterResult {
	t.Helper()
	var result filterResult
	for _, chunk := range chunks {
		for _, step := range f.Process(chunk) {
			result.input += string(step.Input)
			if step.Action != actionNone {
				result.actions = append(result.actions, step.Action)
			}
		}
	}
	return result
}

// The point of remu-xh1.2: the three control keys are child input again, and
// only the prefix plus a command letter belongs to the client.
func TestKeyFilterLeavesControlKeysToTheChild(t *testing.T) {
	f := newKeyFilter(0, false)
	got := runFilter(t, f, []byte{0x1c, 0x1d, 0x1f})
	if want := string([]byte{0x1c, 0x1d, 0x1f}); got.input != want {
		t.Fatalf("input = %q, want %q", got.input, want)
	}
	if len(got.actions) != 0 {
		t.Fatalf("actions = %v, want none", got.actions)
	}
}

func TestKeyFilterHandlesThePrefix(t *testing.T) {
	f := newKeyFilter(0, false)
	got := runFilter(t, f, []byte{0x07, 'd'})
	if len(got.actions) != 1 || got.actions[0] != actionDetach {
		t.Fatalf("actions = %v, want one detach", got.actions)
	}
	if got.input != "" {
		t.Fatalf("input = %q, want none", got.input)
	}

	// A prefix that does not start a command still reaches the child, prefix
	// byte included.
	f = newKeyFilter(0, false)
	got = runFilter(t, f, []byte{0x07, 'x'})
	if got.input != "\x07x" {
		t.Fatalf("input = %q, want the prefix and x", got.input)
	}
	if len(got.actions) != 0 {
		t.Fatalf("actions = %v, want none", got.actions)
	}
}

func TestKeyFilterKeepsAPrefixAcrossReads(t *testing.T) {
	f := newKeyFilter(0, false)
	got := runFilter(t, f, []byte("ls"), []byte{0x07}, []byte("d"))
	if got.input != "ls" {
		t.Fatalf("input = %q, want ls", got.input)
	}
	if len(got.actions) != 1 || got.actions[0] != actionDetach {
		t.Fatalf("actions = %v, want one detach", got.actions)
	}
}

func TestKeyFilterHonoursACustomPrefix(t *testing.T) {
	f := newKeyFilter(0x01, false) // Ctrl-A, screen's key
	got := runFilter(t, f, []byte{0x01, 'd'})
	if len(got.actions) != 1 || got.actions[0] != actionDetach {
		t.Fatalf("actions = %v, want one detach", got.actions)
	}
	// Ctrl-G is just input now.
	f = newKeyFilter(0x01, false)
	got = runFilter(t, f, []byte{0x07, 'd'})
	if got.input != "\x07d" || len(got.actions) != 0 {
		t.Fatalf("input = %q actions = %v, want the bytes to the child", got.input, got.actions)
	}
}

func TestKeyFilterClassicMode(t *testing.T) {
	f := newKeyFilter(0, true)
	got := runFilter(t, f, []byte{0x1c})
	if want := []attachAction{actionDetach}; !reflect.DeepEqual(got.actions, want) {
		t.Fatalf("actions = %v, want %v", got.actions, want)
	}
	if got.input != "" {
		t.Fatalf("input = %q, want none", got.input)
	}

	// The prefix still works in classic mode.
	f = newKeyFilter(0, true)
	got = runFilter(t, f, []byte{0x07, 'c'})
	if want := []attachAction{actionAcquire}; !reflect.DeepEqual(got.actions, want) {
		t.Fatalf("actions = %v, want %v", got.actions, want)
	}
}
