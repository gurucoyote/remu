package termstate

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	headlessterm "github.com/danielgatis/go-headless-term"

	"github.com/gurucoyote/remu/internal/stream"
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

type engine interface {
	Feed(data []byte)
	Resize(rows, cols int)
	Snapshot() Snapshot
	SetResponseWriter(w io.Writer)
	SetAllowCursorQuery(fn func() bool)
}

type Model struct {
	mu        sync.RWMutex
	engine    engine
	updatedAt time.Time
}

func New(rows, cols int) *Model {
	rows, cols = normalizeSize(rows, cols)
	return &Model{
		engine: newHeadlessEngine(rows, cols),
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

// Segment is the screen state after one stretch of output between two resize
// events, rendered at the geometry that was in force during that stretch.
type Segment struct {
	Rows     int       `json:"rows"`
	Cols     int       `json:"cols"`
	At       time.Time `json:"at"`
	Snapshot Snapshot  `json:"snapshot"`
}

// ReconstructSegments replays the event file and returns one snapshot per
// geometry stretch. Without a leading resize event the fallback size is used.
func ReconstructSegments(events []stream.RecordEvent, fallbackRows, fallbackCols int) []Segment {
	rows, cols := fallbackRows, fallbackCols
	for _, ev := range events {
		if ev.Type == stream.EventResize && ev.Rows > 0 && ev.Cols > 0 {
			rows, cols = ev.Rows, ev.Cols
			break
		}
	}

	model := New(rows, cols)
	var segments []Segment
	for _, ev := range events {
		switch ev.Type {
		case stream.EventResize:
			if ev.Rows <= 0 || ev.Cols <= 0 {
				continue
			}
			segments = append(segments, Segment{
				Rows:     rows,
				Cols:     cols,
				At:       ev.Timestamp,
				Snapshot: model.Snapshot(),
			})
			rows, cols = ev.Rows, ev.Cols
			model.Resize(rows, cols)
		case stream.EventOutput:
			model.Feed(ev.Payload)
		}
	}
	segments = append(segments, Segment{
		Rows:     rows,
		Cols:     cols,
		Snapshot: model.Snapshot(),
	})
	return segments
}

// SnapshotFromEvents is the current screen of a stopped session, rebuilt from
// the event file. It falls back to the raw stream for recordings that predate
// the event file.
func SnapshotFromEvents(recordPath, eventsPath string, rows, cols int) (Snapshot, error) {
	events, err := stream.ReadEvents(eventsPath)
	if err != nil {
		return Snapshot{}, err
	}
	if len(events) == 0 {
		return SnapshotRecord(recordPath, rows, cols)
	}
	segments := ReconstructSegments(events, rows, cols)
	return segments[len(segments)-1].Snapshot, nil
}

func (m *Model) Feed(data []byte) {
	if len(data) == 0 {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.engine.Feed(data)
	m.updatedAt = time.Now()
}

func (m *Model) Resize(rows, cols int) {
	rows, cols = normalizeSize(rows, cols)

	m.mu.Lock()
	defer m.mu.Unlock()

	m.engine.Resize(rows, cols)
	m.updatedAt = time.Now()
}

func (m *Model) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	snapshot := m.engine.Snapshot()
	snapshot.UpdatedAt = m.updatedAt
	return snapshot
}

func (m *Model) SetResponseWriter(w io.Writer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.engine.SetResponseWriter(w)
}

func (m *Model) SetAllowCursorQuery(fn func() bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.engine.SetAllowCursorQuery(fn)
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

type headlessEngine struct {
	term *headlessterm.Terminal
}

func newHeadlessEngine(rows, cols int) engine {
	mw := &headlessterm.Middleware{
		DeviceStatus: func(n int, next func(int)) {
			// Keep cursor-position reporting policy outside the emulator.
			if n == 6 {
				return
			}
			next(n)
		},
		IdentifyTerminal: func(b byte, next func(byte)) {
			// Keep DA/DA2 policy outside the emulator for now.
		},
		SetDynamicColor: func(prefix string, index int, terminator string, next func(string, int, string)) {
			// Keep OSC 10/11 replies explicit until they are proven against our tests.
		},
	}
	return &headlessEngine{
		term: headlessterm.New(
			headlessterm.WithSize(rows, cols),
			headlessterm.WithPTYWriter(headlessterm.NoopPTYWriter{}),
			headlessterm.WithMiddleware(mw),
		),
	}
}

func (e *headlessEngine) Feed(data []byte) {
	_, _ = e.term.Write(data)
}

func (e *headlessEngine) Resize(rows, cols int) {
	e.term.Resize(rows, cols)
}

func (e *headlessEngine) SetResponseWriter(w io.Writer) {
	if w == nil {
		w = headlessterm.NoopPTYWriter{}
	}
	e.term.SetPTYWriter(w)
}

func (e *headlessEngine) SetAllowCursorQuery(fn func() bool) {
	mw := e.term.Middleware()
	if mw == nil {
		mw = &headlessterm.Middleware{}
	}
	mw.DeviceStatus = func(n int, next func(int)) {
		if n == 6 {
			if fn != nil && fn() {
				next(n)
			}
			return
		}
		next(n)
	}
	mw.IdentifyTerminal = func(b byte, next func(byte)) {}
	mw.SetDynamicColor = func(prefix string, index int, terminator string, next func(string, int, string)) {}
	e.term.SetMiddleware(mw)
}

func (e *headlessEngine) Snapshot() Snapshot {
	snap := e.term.Snapshot(headlessterm.SnapshotDetailText)
	return Snapshot{
		Rows:      snap.Size.Rows,
		Cols:      snap.Size.Cols,
		CursorRow: snap.Cursor.Row + 1,
		CursorCol: snap.Cursor.Col + 1,
		Alternate: e.term.IsAlternateScreen(),
		Text:      renderSnapshotText(snap.Lines),
	}
}

func renderSnapshotText(lines []headlessterm.SnapshotLine) string {
	if len(lines) == 0 {
		return ""
	}
	rendered := make([]string, len(lines))
	last := -1
	for i, line := range lines {
		rendered[i] = line.Text
		if line.Text != "" {
			last = i
		}
	}
	if last == -1 {
		return ""
	}
	return strings.Join(rendered[:last+1], "\n")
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
