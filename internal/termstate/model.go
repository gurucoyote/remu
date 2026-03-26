package termstate

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/cliofy/govte"
	"github.com/cliofy/govte/terminal"
)

const (
	DefaultRows = 24
	DefaultCols = 80
)

type Snapshot struct {
	Rows      int       `json:"rows"`
	Cols      int       `json:"cols"`
	CursorRow int       `json:"cursor_row"`
	CursorCol int       `json:"cursor_col"`
	Alternate bool      `json:"alternate"`
	Text      string    `json:"text"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Model struct {
	mu        sync.RWMutex
	parser    *govte.Parser
	terminal  *terminal.TerminalBuffer
	rows      int
	cols      int
	alternate bool
	tail      []byte
	updatedAt time.Time
}

func New(rows, cols int) *Model {
	rows, cols = normalizeSize(rows, cols)
	return &Model{
		parser:   govte.NewParser(),
		terminal: terminal.NewTerminalBuffer(cols, rows),
		rows:     rows,
		cols:     cols,
	}
}

func SnapshotRecord(path string, rows, cols int) (Snapshot, error) {
	model := New(rows, cols)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return model.Snapshot(), nil
		}
		return Snapshot{}, err
	}
	model.Feed(data)
	return model.Snapshot(), nil
}

func (m *Model) Feed(data []byte) {
	if len(data) == 0 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.trackAlternateLocked(data)
	m.parser.Advance(m.terminal, data)
	m.updatedAt = time.Now()
}

func (m *Model) Resize(rows, cols int) {
	rows, cols = normalizeSize(rows, cols)

	m.mu.Lock()
	defer m.mu.Unlock()

	m.rows = rows
	m.cols = cols
	m.terminal.Resize(cols, rows)
	m.updatedAt = time.Now()
}

func (m *Model) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	cursorCol, cursorRow := m.terminal.CursorPosition()
	return Snapshot{
		Rows:      m.rows,
		Cols:      m.cols,
		CursorRow: cursorRow + 1,
		CursorCol: cursorCol + 1,
		Alternate: m.alternate,
		Text:      m.terminal.GetDisplay(),
		UpdatedAt: m.updatedAt,
	}
}

func normalizeSize(rows, cols int) (int, int) {
	if rows <= 0 {
		rows = DefaultRows
	}
	if cols <= 0 {
		cols = DefaultCols
	}
	return rows, cols
}

func (m *Model) trackAlternateLocked(data []byte) {
	combined := append(append([]byte(nil), m.tail...), data...)
	m.alternate = detectAlternate(m.alternate, combined)
	if len(combined) > 32 {
		combined = combined[len(combined)-32:]
	}
	m.tail = combined
}

func detectAlternate(current bool, data []byte) bool {
	mode := current
	for _, seq := range []struct {
		token []byte
		value bool
	}{
		{[]byte("\x1b[?47h"), true},
		{[]byte("\x1b[?47l"), false},
		{[]byte("\x1b[?1047h"), true},
		{[]byte("\x1b[?1047l"), false},
		{[]byte("\x1b[?1049h"), true},
		{[]byte("\x1b[?1049l"), false},
	} {
		search := data
		for {
			idx := bytes.Index(search, seq.token)
			if idx < 0 {
				break
			}
			mode = seq.value
			search = search[idx+len(seq.token):]
		}
	}
	return mode
}

func RenderForTerminal(snapshot Snapshot) []byte {
	if snapshot.Text == "" {
		return []byte("\x1b[H\x1b[2J")
	}

	var buf strings.Builder
	buf.WriteString("\x1b[H\x1b[2J")
	lines := strings.Split(snapshot.Text, "\n")
	for i, line := range lines {
		if i > 0 {
			buf.WriteString("\r\n")
		}
		buf.WriteString(line)
	}
	buf.WriteString(fmt.Sprintf("\x1b[%d;%dH", max(snapshot.CursorRow, 1), max(snapshot.CursorCol, 1)))
	return []byte(buf.String())
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
