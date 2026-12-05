package app

import (
	"fmt"
	"testing"

	"github.com/gurucoyote/remu/internal/session"
)

func TestBuildSendPayload(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		textSet  bool
		raw      string
		rawSet   bool
		key      string
		keySet   bool
		noEnter  bool
		want     string
		wantCode int
	}{
		{name: "text appends enter", text: "ls -l", textSet: true, want: "ls -l\r"},
		{name: "text without enter", text: ":q!", textSet: true, noEnter: true, want: ":q!"},
		{name: "raw is exact", raw: "\x1b", rawSet: true, want: "\x1b"},
		{name: "key enter", key: "enter", keySet: true, want: "\r"},
		{name: "key tab", key: "tab", keySet: true, want: "\t"},
		{name: "key esc", key: "esc", keySet: true, want: "\x1b"},
		{name: "key ctrl-c", key: "ctrl-c", keySet: true, want: "\x03"},
		{name: "unknown key", key: "f1", keySet: true, wantCode: ExitCodeUsage},
		{name: "empty raw", rawSet: true, wantCode: ExitCodeUsage},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := buildSendPayload(tc.text, tc.textSet, tc.raw, tc.rawSet, tc.key, tc.keySet, tc.noEnter)
			if tc.wantCode != 0 {
				if err == nil {
					t.Fatalf("expected error, got payload %q", payload)
				}
				if code := ExitCode(err); code != tc.wantCode {
					t.Fatalf("exit code %d, want %d", code, tc.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if string(payload) != tc.want {
				t.Fatalf("payload %q, want %q", payload, tc.want)
			}
		})
	}
}

func TestExitCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "nil", err: nil, want: 0},
		{name: "usage", err: usageError("bad call"), want: ExitCodeUsage},
		{name: "missing session", err: fmt.Errorf("%w: s1", session.ErrSessionNotRunning), want: ExitCodeSessionMissing},
		{name: "controller conflict", err: &session.ControllerConflictError{Session: "s1", Controller: "c1"}, want: ExitCodeControllerClash},
		{name: "other", err: fmt.Errorf("boom"), want: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExitCode(tc.err); got != tc.want {
				t.Fatalf("exit code %d, want %d", got, tc.want)
			}
		})
	}
}

func TestChildCommandDropsSeparator(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{name: "separator", in: []string{"--", "bash", "-lc", "echo hi"}, want: []string{"bash", "-lc", "echo hi"}},
		{name: "without separator", in: []string{"bash", "-lc", "echo hi"}, want: []string{"bash", "-lc", "echo hi"}},
		{name: "empty", in: nil, want: nil},
		{name: "separator only", in: []string{"--"}, want: []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := childCommand(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("childCommand(%q) = %q, want %q", tc.in, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("childCommand(%q) = %q, want %q", tc.in, got, tc.want)
				}
			}
		})
	}
}
