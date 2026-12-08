package app

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/session"
)

func runTextLog(t *testing.T, stamp bool, chunks ...string) string {
	t.Helper()
	var out bytes.Buffer
	log := &textLog{out: &out, stamp: stamp}
	at := time.Date(2026, 12, 8, 20, 15, 3, 0, time.Local)
	for _, chunk := range chunks {
		if err := log.Write([]byte(chunk), at); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := log.Flush(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	return out.String()
}

func TestTextLogStripsEscapeSequences(t *testing.T) {
	got := runTextLog(t, false,
		"\x1b[31mred\x1b[0m line\r\n",
		"\x1b]0;a title\x07after title\n",
	)
	want := "red line\nafter title\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// A sequence split across two reads must not leak its tail as text.
func TestTextLogKeepsEscapeStateAcrossChunks(t *testing.T) {
	got := runTextLog(t, false, "a\x1b[3", "1mB\x1b[0m\n")
	if got != "aB\n" {
		t.Fatalf("got %q, want %q", got, "aB\n")
	}
}

func TestTextLogDropsCarriageReturns(t *testing.T) {
	got := runTextLog(t, false, "10%\r20%\r100%\ndone\n")
	if got != "100%\ndone\n" {
		t.Fatalf("got %q", got)
	}
}

func TestTextLogTimestamps(t *testing.T) {
	got := runTextLog(t, true, "first\nsecond\n")
	want := "20:15:03 first\n20:15:03 second\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTextLogFlushesAnOpenLine(t *testing.T) {
	got := runTextLog(t, false, "prompt$ ")
	if got != "prompt$\n" {
		t.Fatalf("got %q", got)
	}
}

// The text log comes from the same opt-in as the raw stream: without a
// recording there is nothing, and the call says so instead of printing nothing.
func TestReplayTextWithoutRecording(t *testing.T) {
	freshCacheHome(t)
	out, errOut, code := runRootWithError(t, "replay", "--text", "never-recorded")
	if code == 0 {
		t.Fatalf("code 0 without a recording, out %q", out)
	}
	if !strings.Contains(errOut, "no recording") {
		t.Fatalf("message %q does not say why", errOut)
	}
}

func TestReplayTextFlagsAreChecked(t *testing.T) {
	freshCacheHome(t)
	for _, args := range [][]string{
		{"replay", "--timestamps", "x"},
		{"replay", "--text", "--steps", "x"},
		{"replay", "--text", "--timing", "x"},
	} {
		if _, code := runRoot(t, args...); code != ExitCodeUsage {
			t.Fatalf("%v: code %d, want %d", args, code, ExitCodeUsage)
		}
	}
}

// A real recording: the text log drops the colours a program writes and keeps
// the words, which is the whole point of the flag.
func TestReplayTextFromARecording(t *testing.T) {
	freshCacheHome(t)
	name := "textlog"
	startSessionConfigForAppTest(t, session.Config{
		Name:     name,
		Command:  []string{"/bin/sh", "-c", "printf '\\033[32mgreen-words\\033[0m\\n'; sleep 0.4"},
		NoPrompt: true,
		Rows:     10,
		Cols:     40,
		Record:   true,
	})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		paths, err := session.ResolvePaths(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(paths.RecordPath); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)

	out, code := runRoot(t, "replay", "--text", name)
	if code != 0 {
		t.Fatalf("code %d, out %q", code, out)
	}
	if !strings.Contains(out, "green-words") {
		t.Fatalf("text log %q lacks the words", out)
	}
	if strings.Contains(out, "\x1b") {
		t.Fatalf("text log %q still carries escape sequences", out)
	}

	out, code = runRoot(t, "replay", "--text", "--timestamps", name)
	if code != 0 {
		t.Fatalf("timestamps: code %d", code)
	}
	// "20:15:03 green-words" - a clock, a space, the line.
	fields := strings.Fields(strings.SplitN(out, "\n", 2)[0])
	if len(fields) < 2 || strings.Count(fields[0], ":") != 2 {
		t.Fatalf("line %q has no timestamp", fields)
	}
}
