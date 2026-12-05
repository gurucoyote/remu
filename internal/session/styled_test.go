package session

import (
	"strings"
	"testing"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/termstate"
)

func TestIntegrationStyledScreenReportsAttributesAndCursor(t *testing.T) {
	setTempCacheHome(t)

	td := startSizedTestDaemon(t, uniqueTestSessionName("styled-int"), []string{"/bin/sh"}, true, 24, 80)
	stopped := false
	defer func() {
		if !stopped {
			td.stop(t)
		}
	}()

	c1 := attachTestClient(t, td.paths, td.name, "c1", true, true)
	defer c1.close()

	waitForStatus(t, td.paths, td.name, func(state protocol.Status) bool {
		return state.ControllerClientID == "c1"
	})

	// Bold red, underlined and reverse-video runs in one line. The sleep keeps
	// the shell from redrawing its prompt over the line while we read it.
	if err := c1.sendInput("printf '\\033[1;31mERR\\033[0m \\033[4mUND\\033[0m \\033[7mREV\\033[0m\\n'; sleep 1\r"); err != nil {
		t.Fatalf("sendInput colours: %v", err)
	}
	waitForScreen(t, td.paths, td.name, func(snapshot protocol.ScreenSnapshot) bool {
		return strings.Contains(snapshot.Text, "ERR UND REV")
	})

	screen := waitForStyled(t, td.paths, td.name, func(screen protocol.StyledScreen) bool {
		return findSpan(screen, "ERR") != nil
	})
	if screen.Version != 1 {
		t.Fatalf("schema version %d, want 1", screen.Version)
	}

	bold := findSpan(screen, "ERR")
	if bold == nil {
		t.Fatalf("no span for ERR in %+v", screen.Spans)
	}
	if !bold.Bold {
		t.Fatalf("ERR is not bold: %+v", *bold)
	}
	if bold.Fg == "" {
		t.Fatalf("ERR has no foreground colour: %+v", *bold)
	}

	underlined := findSpan(screen, "UND")
	if underlined == nil || underlined.Underline == "" {
		t.Fatalf("UND carries no underline: %+v", underlined)
	}

	reverse := findSpan(screen, "REV")
	if reverse == nil || !reverse.Reverse {
		t.Fatalf("REV carries no reverse video: %+v", reverse)
	}

	// Columns in the schema must follow the screen: ERR left of UND left of REV.
	if !(bold.Row == underlined.Row && bold.Row == reverse.Row) {
		t.Fatalf("spans on different rows: %+v", screen.Spans)
	}
	if !(bold.Col < underlined.Col && underlined.Col < reverse.Col) {
		t.Fatalf("span columns out of order: ERR %d, UND %d, REV %d", bold.Col, underlined.Col, reverse.Col)
	}
	if underlined.Col != bold.Col+4 || reverse.Col != underlined.Col+4 {
		t.Fatalf("span columns do not match the text: ERR %d, UND %d, REV %d", bold.Col, underlined.Col, reverse.Col)
	}

	// A cursor movement has to land in the same place in the schema. The sleep
	// holds the prompt back long enough to read the position.
	if err := c1.sendInput("printf '\\033[10;7H'; sleep 2\r"); err != nil {
		t.Fatalf("sendInput cursor move: %v", err)
	}
	moved := waitForStyled(t, td.paths, td.name, func(screen protocol.StyledScreen) bool {
		return screen.CursorRow == 10 && screen.CursorCol == 7
	})
	if moved.CursorRow != 10 || moved.CursorCol != 7 {
		t.Fatalf("cursor at %d:%d, want 10:7", moved.CursorRow, moved.CursorCol)
	}

	if err := c1.sendInput("exit\r"); err != nil {
		t.Fatalf("sendInput exit: %v", err)
	}
	select {
	case <-td.errCh:
		stopped = true
	case <-time.After(5 * time.Second):
		t.Fatal("daemon did not exit")
	}

	// The stopped session must answer the same schema, rebuilt from events.
	closed := reconstructedStyled(t, td.paths, td.name)
	if closed.Rows != 24 || closed.Cols != 80 {
		t.Fatalf("reconstructed size %dx%d, want 80x24", closed.Cols, closed.Rows)
	}
	if !strings.Contains(closed.Text, "ERR UND REV") {
		t.Fatalf("reconstructed text lost the styled line: %q", closed.Text)
	}
	if span := findSpan(closed, "REV"); span == nil || !span.Reverse {
		t.Fatalf("reconstructed screen lost the reverse attribute: %+v", closed.Spans)
	}
}

// reconstructedStyled is what `screen --json` does for a stopped session.
func reconstructedStyled(t *testing.T, paths Paths, sessionName string) protocol.StyledScreen {
	t.Helper()
	meta, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	styled, err := termstate.StyledFromEvents(paths.RecordPath, paths.EventsPath, meta.Rows, meta.Cols)
	if err != nil {
		t.Fatalf("StyledFromEvents: %v", err)
	}
	screen := protocol.StyledScreen{
		Version:   styled.Version,
		Rows:      styled.Rows,
		Cols:      styled.Cols,
		CursorRow: styled.CursorRow,
		CursorCol: styled.CursorCol,
		Alternate: styled.Alternate,
		Text:      styled.Text,
		UpdatedAt: styled.UpdatedAt,
	}
	for _, span := range styled.Spans {
		screen.Spans = append(screen.Spans, protocol.StyledSpan{
			Row:       span.Row,
			Col:       span.Col,
			Text:      span.Text,
			Fg:        span.Fg,
			Bg:        span.Bg,
			Bold:      span.Bold,
			Dim:       span.Dim,
			Italic:    span.Italic,
			Reverse:   span.Reverse,
			Underline: span.Underline,
			Link:      span.Link,
		})
	}
	return screen
}

func findSpan(screen protocol.StyledScreen, text string) *protocol.StyledSpan {
	for i := range screen.Spans {
		if screen.Spans[i].Text == text {
			return &screen.Spans[i]
		}
	}
	return nil
}

func waitForStyled(t *testing.T, paths Paths, sessionName string, ok func(protocol.StyledScreen) bool) protocol.StyledScreen {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var last protocol.StyledScreen
	var err error
	for time.Now().Before(deadline) {
		last, err = QueryStyled(paths, sessionName)
		if err == nil && ok(last) {
			return last
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("QueryStyled: %v", err)
	}
	t.Fatalf("styled screen did not reach the expected state: %+v", last)
	return last
}
