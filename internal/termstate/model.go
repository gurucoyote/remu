package termstate

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"
	"unsafe"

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
	mu           sync.RWMutex
	parser       *govte.Parser
	primary      *terminal.TerminalBuffer
	alternateBuf *terminal.TerminalBuffer
	rows         int
	cols         int
	alternate    bool
	updatedAt    time.Time
}

func New(rows, cols int) *Model {
	rows, cols = normalizeSize(rows, cols)
	return &Model{
		parser:       govte.NewParser(),
		primary:      terminal.NewTerminalBuffer(cols, rows),
		alternateBuf: terminal.NewTerminalBuffer(cols, rows),
		rows:         rows,
		cols:         cols,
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

	m.parser.Advance(newPerformer(m), data)
	m.updatedAt = time.Now()
}

func (m *Model) Resize(rows, cols int) {
	rows, cols = normalizeSize(rows, cols)

	m.mu.Lock()
	defer m.mu.Unlock()

	m.rows = rows
	m.cols = cols
	m.primary.Resize(cols, rows)
	m.alternateBuf.Resize(cols, rows)
	m.updatedAt = time.Now()
}

func (m *Model) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	cursorCol, cursorRow := m.activeBufferLocked().CursorPosition()
	return Snapshot{
		Rows:      m.rows,
		Cols:      m.cols,
		CursorRow: cursorRow + 1,
		CursorCol: cursorCol + 1,
		Alternate: m.alternate,
		Text:      m.activeBufferLocked().GetDisplay(),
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

func (m *Model) activeBufferLocked() *terminal.TerminalBuffer {
	if m.alternate {
		return m.alternateBuf
	}
	return m.primary
}

func (m *Model) enterAlternateLocked(clear bool) {
	m.alternate = true
	if clear {
		m.alternateBuf = terminal.NewTerminalBuffer(m.cols, m.rows)
	}
}

func (m *Model) leaveAlternateLocked() {
	m.alternate = false
}

type performer struct {
	model *Model
}

func newPerformer(model *Model) *performer {
	return &performer{model: model}
}

func (p *performer) Print(c rune) {
	p.model.activeBufferLocked().Print(c)
}

func (p *performer) Execute(b byte) {
	p.model.activeBufferLocked().Execute(b)
}

func (p *performer) Hook(params *govte.Params, intermediates []byte, ignore bool, action rune) {
	p.model.activeBufferLocked().Hook(params, intermediates, ignore, action)
}

func (p *performer) Put(b byte) {
	p.model.activeBufferLocked().Put(b)
}

func (p *performer) Unhook() {
	p.model.activeBufferLocked().Unhook()
}

func (p *performer) OscDispatch(params [][]byte, bellTerminated bool) {
	p.model.activeBufferLocked().OscDispatch(params, bellTerminated)
}

func (p *performer) CsiDispatch(params *govte.Params, intermediates []byte, ignore bool, action rune) {
	if ignore {
		p.model.activeBufferLocked().CsiDispatch(params, intermediates, ignore, action)
		return
	}
	if len(intermediates) > 0 && intermediates[0] == '?' && (action == 'h' || action == 'l') {
		enable := action == 'h'
		for _, mode := range extractModes(params) {
			switch mode {
			case 47, 1047:
				if enable {
					p.model.enterAlternateLocked(true)
				} else {
					p.model.leaveAlternateLocked()
				}
			case 1049:
				if enable {
					p.model.enterAlternateLocked(true)
				} else {
					p.model.leaveAlternateLocked()
				}
			default:
			}
		}
		return
	}
	switch action {
	case 'L':
		insertLines(p.model.activeBufferLocked(), firstMode(params, 1))
		return
	case 'M':
		deleteLines(p.model.activeBufferLocked(), firstMode(params, 1))
		return
	case 'P':
		deleteChars(p.model.activeBufferLocked(), firstMode(params, 1))
		return
	case 'X':
		eraseChars(p.model.activeBufferLocked(), firstMode(params, 1))
		return
	case '@':
		insertBlank(p.model.activeBufferLocked(), firstMode(params, 1))
		return
	}
	p.model.activeBufferLocked().CsiDispatch(params, intermediates, ignore, action)
}

func (p *performer) EscDispatch(intermediates []byte, ignore bool, b byte) {
	p.model.activeBufferLocked().EscDispatch(intermediates, ignore, b)
}

func extractModes(params *govte.Params) []uint16 {
	if params == nil {
		return nil
	}
	groups := params.Iter()
	out := make([]uint16, 0, len(groups))
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		out = append(out, group[0])
	}
	return out
}

func firstMode(params *govte.Params, fallback int) int {
	modes := extractModes(params)
	if len(modes) == 0 || modes[0] == 0 {
		return fallback
	}
	return int(modes[0])
}

func insertBlank(tb *terminal.TerminalBuffer, count int) {
	if count <= 0 {
		return
	}
	width := terminalWidth(tb)
	cursor := terminalCursor(tb)
	row := terminalRow(tb, cursor.Y)
	row.EnsureWidth(width)
	if cursor.X >= width {
		return
	}
	if count > width-cursor.X {
		count = width - cursor.X
	}
	copy(row.Columns[cursor.X+count:], row.Columns[cursor.X:width-count])
	for i := 0; i < count; i++ {
		row.Columns[cursor.X+i] = terminal.EmptyTerminalCharacter()
	}
	setTerminalRow(tb, cursor.Y, row)
}

func deleteChars(tb *terminal.TerminalBuffer, count int) {
	if count <= 0 {
		return
	}
	width := terminalWidth(tb)
	cursor := terminalCursor(tb)
	row := terminalRow(tb, cursor.Y)
	row.EnsureWidth(width)
	if cursor.X >= width {
		return
	}
	if count > width-cursor.X {
		count = width - cursor.X
	}
	copy(row.Columns[cursor.X:], row.Columns[cursor.X+count:])
	for i := width - count; i < width; i++ {
		row.Columns[i] = terminal.EmptyTerminalCharacter()
	}
	setTerminalRow(tb, cursor.Y, row)
}

func eraseChars(tb *terminal.TerminalBuffer, count int) {
	if count <= 0 {
		return
	}
	width := terminalWidth(tb)
	cursor := terminalCursor(tb)
	row := terminalRow(tb, cursor.Y)
	row.EnsureWidth(width)
	if cursor.X >= width {
		return
	}
	if count > width-cursor.X {
		count = width - cursor.X
	}
	for i := 0; i < count; i++ {
		row.Columns[cursor.X+i] = terminal.EmptyTerminalCharacter()
	}
	setTerminalRow(tb, cursor.Y, row)
}

func insertLines(tb *terminal.TerminalBuffer, count int) {
	if count <= 0 {
		return
	}
	width := terminalWidth(tb)
	cursor := terminalCursor(tb)
	top, bottom := scrollBounds(tb)
	if cursor.Y < top || cursor.Y > bottom {
		return
	}
	if count > bottom-cursor.Y+1 {
		count = bottom - cursor.Y + 1
	}
	viewport := terminalViewport(tb)
	copy(viewport[cursor.Y+count:bottom+1], viewport[cursor.Y:bottom+1-count])
	for i := 0; i < count; i++ {
		viewport[cursor.Y+i] = terminal.NewRowWithWidth(width)
	}
}

func deleteLines(tb *terminal.TerminalBuffer, count int) {
	if count <= 0 {
		return
	}
	width := terminalWidth(tb)
	cursor := terminalCursor(tb)
	top, bottom := scrollBounds(tb)
	if cursor.Y < top || cursor.Y > bottom {
		return
	}
	if count > bottom-cursor.Y+1 {
		count = bottom - cursor.Y + 1
	}
	viewport := terminalViewport(tb)
	copy(viewport[cursor.Y:bottom+1-count], viewport[cursor.Y+count:bottom+1])
	for i := 0; i < count; i++ {
		viewport[bottom-i] = terminal.NewRowWithWidth(width)
	}
}

func terminalWidth(tb *terminal.TerminalBuffer) int {
	return int(intField(tb, "width"))
}

func terminalHeight(tb *terminal.TerminalBuffer) int {
	return int(intField(tb, "height"))
}

func terminalCursor(tb *terminal.TerminalBuffer) *terminal.Cursor {
	return fieldPtr[terminal.Cursor](tb, "cursor")
}

func terminalViewport(tb *terminal.TerminalBuffer) []terminal.Row {
	return *fieldPtr[[]terminal.Row](tb, "viewport")
}

func terminalRow(tb *terminal.TerminalBuffer, row int) terminal.Row {
	viewport := terminalViewport(tb)
	if row < 0 || row >= len(viewport) {
		return terminal.NewRowWithWidth(terminalWidth(tb))
	}
	return viewport[row]
}

func setTerminalRow(tb *terminal.TerminalBuffer, row int, value terminal.Row) {
	viewport := terminalViewport(tb)
	if row < 0 || row >= len(viewport) {
		return
	}
	viewport[row] = value
}

func scrollBounds(tb *terminal.TerminalBuffer) (int, int) {
	height := terminalHeight(tb)
	field := reflect.ValueOf(tb).Elem().FieldByName("scrollRegion")
	if !field.IsValid() || field.IsNil() {
		return 0, height - 1
	}
	region := field.Elem()
	top := int(region.FieldByName("top").Int())
	bottom := int(region.FieldByName("bottom").Int())
	return top, bottom
}

func intField(tb *terminal.TerminalBuffer, name string) int64 {
	field := reflect.ValueOf(tb).Elem().FieldByName(name)
	return field.Int()
}

func fieldPtr[T any](tb *terminal.TerminalBuffer, name string) *T {
	field := reflect.ValueOf(tb).Elem().FieldByName(name)
	return (*T)(unsafe.Pointer(field.UnsafeAddr()))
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
