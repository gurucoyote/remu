package termstate

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	headlessterm "github.com/danielgatis/go-headless-term"

	"github.com/gurucoyote/remu/internal/stream"
)

const (
	DefaultRows = 24
	DefaultCols = 80
	// DefaultHistoryLines is how many lines scrolled off the top are kept for
	// reading. A session started with REMU_HISTORY=0 keeps none, which is the
	// behaviour before history existed.
	DefaultHistoryLines = 1000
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
	Styled() StyledSnapshot
	SetResponseWriter(w io.Writer)
	HistoryCount() int
	HistoryLines(lastN int) []string
}

type Model struct {
	mu        sync.RWMutex
	engine    engine
	updatedAt time.Time
}

func New(rows, cols int) *Model {
	return NewWithHistory(rows, cols, DefaultHistoryLines)
}

// NewWithHistory builds a model that keeps up to historyLines lines above the
// visible screen. Zero keeps none; the screen model then only knows what is
// visible, as it did before history existed.
func NewWithHistory(rows, cols, historyLines int) *Model {
	rows, cols = normalizeSize(rows, cols)
	return &Model{
		engine: newHeadlessEngine(rows, cols, historyLines),
	}
}

func SnapshotRecord(path string, rows, cols int) (Snapshot, error) {
	return SnapshotRecordWithHistory(path, rows, cols, DefaultHistoryLines)
}

// SnapshotRecordWithHistory renders a raw stream at a chosen history size.
func SnapshotRecordWithHistory(path string, rows, cols, historyLines int) (Snapshot, error) {
	model := NewWithHistory(rows, cols, historyLines)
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
	return ReconstructSegmentsWithHistory(events, fallbackRows, fallbackCols, DefaultHistoryLines)
}

// ReconstructSegmentsWithHistory is the same reconstruction at a chosen
// history size, so a reader with REMU_HISTORY=0 sees the same screens the live
// model would have shown.
func ReconstructSegmentsWithHistory(events []stream.RecordEvent, fallbackRows, fallbackCols, historyLines int) []Segment {
	rows, cols := fallbackRows, fallbackCols
	for _, ev := range events {
		if ev.Type == stream.EventResize && ev.Rows > 0 && ev.Cols > 0 {
			rows, cols = ev.Rows, ev.Cols
			break
		}
	}

	model := NewWithHistory(rows, cols, historyLines)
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
	return SnapshotFromEventsWithHistory(recordPath, eventsPath, rows, cols, DefaultHistoryLines)
}

// SnapshotFromEventsWithHistory is SnapshotFromEvents at a chosen history size.
func SnapshotFromEventsWithHistory(recordPath, eventsPath string, rows, cols, historyLines int) (Snapshot, error) {
	events, err := stream.ReadEventsWithOutput(eventsPath, recordPath)
	if err != nil {
		return Snapshot{}, err
	}
	if len(events) == 0 {
		return SnapshotRecordWithHistory(recordPath, rows, cols, historyLines)
	}
	segments := ReconstructSegmentsWithHistory(events, rows, cols, historyLines)
	return segments[len(segments)-1].Snapshot, nil
}

// HistoryFromEvents rebuilds the scrolled-off lines of a stopped session from
// the event file, or from the raw stream when no events exist.
func HistoryFromEvents(recordPath, eventsPath string, rows, cols, historyLines, lastN int) ([]string, error) {
	events, err := stream.ReadEventsWithOutput(eventsPath, recordPath)
	if err != nil {
		return nil, err
	}
	var model *Model
	if len(events) == 0 {
		model = NewWithHistory(rows, cols, historyLines)
		data, err := os.ReadFile(recordPath)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
		model.Feed(data)
		return model.History(lastN), nil
	}
	startRows, startCols := initialGeometry(events, rows, cols)
	model = NewWithHistory(startRows, startCols, historyLines)
	for _, ev := range events {
		switch ev.Type {
		case stream.EventResize:
			if ev.Rows > 0 && ev.Cols > 0 {
				model.Resize(ev.Rows, ev.Cols)
			}
		case stream.EventOutput:
			model.Feed(ev.Payload)
		}
	}
	return model.History(lastN), nil
}

// Span is a run of cells that share one style, as far as the sidecar models
// it. Fields the emulator does not know stay empty instead of being guessed.
type Span struct {
	Row           int    `json:"row"`
	Col           int    `json:"col"`
	Text          string `json:"text"`
	Fg            string `json:"fg,omitempty"`
	Bg            string `json:"bg,omitempty"`
	Bold          bool   `json:"bold,omitempty"`
	Dim           bool   `json:"dim,omitempty"`
	Italic        bool   `json:"italic,omitempty"`
	Reverse       bool   `json:"reverse,omitempty"`
	Strikethrough bool   `json:"strikethrough,omitempty"`
	Underline     string `json:"underline,omitempty"`
	Link          string `json:"link,omitempty"`
}

// StyledSnapshot is the screen with attributes. Version is the schema version
// documented in planning/screen-json-v1.md.
type StyledSnapshot struct {
	Version   int       `json:"version"`
	Rows      int       `json:"rows"`
	Cols      int       `json:"cols"`
	CursorRow int       `json:"cursor_row"`
	CursorCol int       `json:"cursor_col"`
	Alternate bool      `json:"alternate"`
	Text      string    `json:"text"`
	Spans     []Span    `json:"spans"`
	UpdatedAt time.Time `json:"updated_at"`
}

const SchemaVersion = 1

// Styled returns the screen with per-span attributes.
func (m *Model) Styled() StyledSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	styled := m.engine.Styled()
	styled.Version = SchemaVersion
	styled.UpdatedAt = m.updatedAt
	return styled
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

// HistoryCount is the number of lines the model keeps above the visible screen.
func (m *Model) HistoryCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.engine.HistoryCount()
}

// History returns up to lastN of the most recent scrolled-off lines, oldest
// first. A lastN above what the model kept returns everything it has.
func (m *Model) History(lastN int) []string {
	if lastN <= 0 {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.engine.HistoryLines(lastN)
}

func (m *Model) SetResponseWriter(w io.Writer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.engine.SetResponseWriter(w)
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

func newHeadlessEngine(rows, cols, historyLines int) engine {
	// Terminal queries have one owner: the session's query filter answers DA2 and
	// OSC 10/11, and the screen model answers the cursor position. So the model
	// must not answer DA2 or colours itself, but it must answer DSR: only the
	// model knows where its cursor is, and the answer has to be the same whether
	// or not a client is attached.
	mw := &headlessterm.Middleware{
		IdentifyTerminal: func(b byte, next func(byte)) {
			// Keep DA/DA2 policy outside the emulator for now.
		},
		SetDynamicColor: func(prefix string, index int, terminator string, next func(string, int, string)) {
			// Keep OSC 10/11 replies explicit until they are proven against our tests.
		},
	}
	opts := []headlessterm.Option{
		headlessterm.WithSize(rows, cols),
		headlessterm.WithPTYWriter(headlessterm.NoopPTYWriter{}),
		headlessterm.WithMiddleware(mw),
	}
	if historyLines > 0 {
		opts = append(opts, headlessterm.WithScrollback(headlessterm.NewMemoryScrollback(historyLines)))
	}
	return &headlessEngine{
		term: headlessterm.New(opts...),
	}
}

func (e *headlessEngine) Feed(data []byte) {
	_, _ = e.term.Write(data)
}

func (e *headlessEngine) HistoryCount() int {
	return e.term.ScrollbackLen()
}

func (e *headlessEngine) HistoryLines(lastN int) []string {
	total := e.term.ScrollbackLen()
	if total == 0 {
		return nil
	}
	if lastN > total {
		lastN = total
	}
	lines := make([]string, 0, lastN)
	for i := total - lastN; i < total; i++ {
		lines = append(lines, cellsText(e.term.ScrollbackLine(i)))
	}
	return lines
}

// cellsText renders one scrolled-off line as text. The wide spacer cells of
// double-width characters carry no character of their own.
func cellsText(cells []headlessterm.Cell) string {
	var buf strings.Builder
	for _, cell := range cells {
		if cell.Flags&headlessterm.CellFlagWideCharSpacer != 0 {
			continue
		}
		buf.WriteRune(cell.Char)
	}
	return strings.TrimRight(buf.String(), " ")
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

// StyledFromEvents rebuilds the current screen with attributes from the event
// file, or from the raw stream when no events exist.
func StyledFromEvents(recordPath, eventsPath string, rows, cols int) (StyledSnapshot, error) {
	events, err := stream.ReadEventsWithOutput(eventsPath, recordPath)
	if err != nil {
		return StyledSnapshot{}, err
	}
	if len(events) == 0 {
		model := New(rows, cols)
		data, err := os.ReadFile(recordPath)
		if err != nil {
			if os.IsNotExist(err) {
				return model.Styled(), nil
			}
			return StyledSnapshot{}, err
		}
		model.Feed(data)
		return model.Styled(), nil
	}

	startRows, startCols := initialGeometry(events, rows, cols)
	model := New(startRows, startCols)
	for _, ev := range events {
		switch ev.Type {
		case stream.EventResize:
			if ev.Rows > 0 && ev.Cols > 0 {
				model.Resize(ev.Rows, ev.Cols)
			}
		case stream.EventOutput:
			model.Feed(ev.Payload)
		}
	}
	return model.Styled(), nil
}

// initialGeometry is the size the first output was rendered at.
func initialGeometry(events []stream.RecordEvent, fallbackRows, fallbackCols int) (int, int) {
	for _, ev := range events {
		if ev.Type == stream.EventResize && ev.Rows > 0 && ev.Cols > 0 {
			return ev.Rows, ev.Cols
		}
	}
	return fallbackRows, fallbackCols
}

func (e *headlessEngine) Styled() StyledSnapshot {
	snap := e.term.Snapshot(headlessterm.SnapshotDetailStyled)
	defaultFg := hexColor(headlessterm.DefaultForeground)
	defaultBg := hexColor(headlessterm.DefaultBackground)
	out := StyledSnapshot{
		Rows:      snap.Size.Rows,
		Cols:      snap.Size.Cols,
		CursorRow: snap.Cursor.Row + 1,
		CursorCol: snap.Cursor.Col + 1,
		Alternate: e.term.IsAlternateScreen(),
		Text:      renderSnapshotText(snap.Lines),
	}
	for row, line := range snap.Lines {
		col := 0
		for _, segment := range line.Segments {
			width := utf8.RuneCountInString(segment.Text)
			// Padding spaces carry no style of their own and would stretch
			// every run to the full width.
			text := strings.TrimRight(segment.Text, " ")
			if isDefaultWhitespace(segment, defaultFg, defaultBg) || text == "" {
				col += width
				continue
			}
			span := Span{
				Row:           row + 1,
				Col:           col + 1,
				Text:          text,
				Fg:            normalizeColor(segment.Fg, defaultFg),
				Bg:            normalizeColor(segment.Bg, defaultBg),
				Bold:          segment.Attributes.Bold,
				Dim:           segment.Attributes.Dim,
				Italic:        segment.Attributes.Italic,
				Reverse:       segment.Attributes.Reverse,
				Strikethrough: segment.Attributes.Strikethrough,
				Underline:     segment.Attributes.Underline,
			}
			if segment.Hyperlink != nil {
				span.Link = segment.Hyperlink.URI
			}
			out.Spans = append(out.Spans, span)
			col += width
		}
	}
	if out.Spans == nil {
		out.Spans = []Span{}
	}
	return out
}

// isDefaultWhitespace drops runs that are only padding: they carry no
// information, and keeping them would bloat every line to the full width. The
// emulator resolves every cell to concrete colours, so "default" is the
// theme's default colour, not an empty string.
func isDefaultWhitespace(segment headlessterm.SnapshotSegment, defaultFg, defaultBg string) bool {
	if strings.TrimSpace(segment.Text) != "" {
		return false
	}
	if normalizeColor(segment.Fg, defaultFg) != "" || normalizeColor(segment.Bg, defaultBg) != "" {
		return false
	}
	if segment.UnderlineColor != "" {
		return false
	}
	if segment.Attributes != (headlessterm.SnapshotAttrs{}) {
		return false
	}
	return segment.Hyperlink == nil
}

// normalizeColor reports "" for the emulator's default colour, so the schema
// only names colours the program actually chose.
func normalizeColor(value, defaultColor string) string {
	if value == defaultColor {
		return ""
	}
	return value
}

func hexColor(c color.RGBA) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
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

// RepaintForTerminal is what an attaching viewer gets: the child's screen mode
// plus the text redraw. A viewer of vim has to end up in the alternate screen,
// otherwise a later 1049l from the child wipes the terminal and the human loses
// the shell behind it.
func RepaintForTerminal(snapshot Snapshot) []byte {
	var buf strings.Builder
	if snapshot.Alternate {
		buf.WriteString("\x1b[?1049h")
	} else {
		buf.WriteString("\x1b[?1049l")
	}
	buf.Write(RenderForTerminal(snapshot))
	return []byte(buf.String())
}

// RepaintStyledForTerminal is RepaintForTerminal with colours and attributes:
// the viewer gets the same spans the sidecar reports, as SGR sequences. Colour
// values are truecolour, so a 256-colour palette entry arrives as the RGB the
// model resolved it to.
func RepaintStyledForTerminal(s StyledSnapshot) []byte {
	var buf strings.Builder
	if s.Alternate {
		buf.WriteString("\x1b[?1049h")
	} else {
		buf.WriteString("\x1b[?1049l")
	}
	buf.WriteString("\x1b[H\x1b[2J")

	byRow := make(map[int][]Span, len(s.Spans))
	for _, span := range s.Spans {
		byRow[span.Row] = append(byRow[span.Row], span)
	}
	lines := strings.Split(s.Text, "\n")
	for row := range lines {
		buf.WriteString(fmt.Sprintf("\x1b[%d;1H", row+1))
		col := 1
		for _, span := range byRow[row+1] {
			if span.Text == "" {
				continue
			}
			if span.Col > col {
				buf.WriteString(strings.Repeat(" ", span.Col-col))
			}
			buf.WriteString(spanSGR(span))
			if span.Link != "" {
				buf.WriteString("\x1b]8;;" + span.Link + "\x1b\\")
			}
			buf.WriteString(span.Text)
			if span.Link != "" {
				buf.WriteString("\x1b]8;;\x1b\\")
			}
			buf.WriteString("\x1b[0m")
			col = span.Col + utf8.RuneCountInString(span.Text)
		}
		buf.WriteString("\x1b[K")
	}
	buf.WriteString(fmt.Sprintf("\x1b[%d;%dH", max(s.CursorRow, 1), max(s.CursorCol, 1)))
	return []byte(buf.String())
}

// spanSGR turns one span into an SGR sequence starting with a reset, so no
// attribute leaks from the span before it.
func spanSGR(span Span) string {
	params := []string{"0"}
	if span.Bold {
		params = append(params, "1")
	}
	if span.Dim {
		params = append(params, "2")
	}
	if span.Italic {
		params = append(params, "3")
	}
	switch span.Underline {
	case "":
	case "double":
		params = append(params, "21")
	default:
		params = append(params, "4")
	}
	if span.Reverse {
		params = append(params, "7")
	}
	if span.Strikethrough {
		params = append(params, "9")
	}
	var buf strings.Builder
	buf.WriteString("\x1b[" + strings.Join(params, ";") + "m")
	if r, g, b, ok := parseHexColor(span.Fg); ok {
		fmt.Fprintf(&buf, "\x1b[38;2;%d;%d;%dm", r, g, b)
	}
	if r, g, b, ok := parseHexColor(span.Bg); ok {
		fmt.Fprintf(&buf, "\x1b[48;2;%d;%d;%dm", r, g, b)
	}
	return buf.String()
}

func parseHexColor(value string) (r, g, b int, ok bool) {
	if len(value) != 7 || value[0] != '#' {
		return 0, 0, 0, false
	}
	var rgb [3]uint8
	for i := range 3 {
		hi, okHi := hexDigit(value[1+i*2])
		lo, okLo := hexDigit(value[2+i*2])
		if !okHi || !okLo {
			return 0, 0, 0, false
		}
		rgb[i] = hi<<4 | lo
	}
	return int(rgb[0]), int(rgb[1]), int(rgb[2]), true
}

func hexDigit(c byte) (uint8, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
