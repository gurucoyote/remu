package app

import (
	"testing"
)

func TestDiffLines(t *testing.T) {
	cases := []struct {
		name     string
		oldText  string
		newText  string
		expected []LineChange
	}{
		{
			name:     "identical",
			oldText:  "a\nb\nc",
			newText:  "a\nb\nc",
			expected: nil,
		},
		{
			name:    "replaced line",
			oldText: "a\nb\nc",
			newText: "a\nB\nc",
			expected: []LineChange{
				{Line: 2, Old: "b", New: "B"},
			},
		},
		{
			name:    "inserted line",
			oldText: "a\nc",
			newText: "a\nb\nc",
			expected: []LineChange{
				{Line: 2, New: "b"},
			},
		},
		{
			name:    "removed line",
			oldText: "a\nb\nc",
			newText: "a\nc",
			expected: []LineChange{
				{Line: 2, Old: "b"},
			},
		},
		{
			name:    "appended line",
			oldText: "a\nb",
			newText: "a\nb\nc",
			expected: []LineChange{
				{Line: 3, New: "c"},
			},
		},
		{
			name:     "empty screen to content",
			oldText:  "",
			newText:  "hello",
			expected: []LineChange{{Line: 1, New: "hello"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := diffLines(tc.oldText, tc.newText)
			if len(got) != len(tc.expected) {
				t.Fatalf("got %d changes %+v, want %d %+v", len(got), got, len(tc.expected), tc.expected)
			}
			for i := range got {
				if got[i] != tc.expected[i] {
					t.Fatalf("change %d = %+v, want %+v", i, got[i], tc.expected[i])
				}
			}
		})
	}
}

func TestLineNumbers(t *testing.T) {
	changes := []LineChange{{Line: 3, Old: "a"}, {Line: 3, New: "b"}, {Line: 5, New: "c"}}
	if got := lineNumbers(changes); got != "3, 5" {
		t.Fatalf("lineNumbers = %q, want %q", got, "3, 5")
	}
	if got := lineNumbers(nil); got != "" {
		t.Fatalf("lineNumbers(nil) = %q, want empty", got)
	}
}
