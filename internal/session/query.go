package session

import (
	"bytes"

	"github.com/esar/tools/go/ptyshare/internal/termstate"
)

const (
	defaultDA2Response       = "\x1b[>0;115;0c"
	defaultForegroundReply   = "\x1b]10;rgb:ffff/ffff/ffff\x07"
	defaultBackgroundReply   = "\x1b]11;rgb:0000/0000/0000\x07"
	maxQueryPendingBytes     = 64
)

type terminalQueryResponder struct {
	pending []byte
}

func (r *terminalQueryResponder) Process(chunk []byte, snapshot func() termstate.Snapshot, allowCursorQuery func() bool) ([]byte, [][]byte) {
	if len(chunk) == 0 && len(r.pending) == 0 {
		return nil, nil
	}

	data := append(append([]byte(nil), r.pending...), chunk...)
	r.pending = nil

	var out bytes.Buffer
	var replies [][]byte
	cursor := 0

	for cursor < len(data) {
		consumed, forward, reply, partial := matchTerminalQuery(data[cursor:], snapshot, allowCursorQuery)
		switch {
		case partial:
			r.pending = append(r.pending[:0], data[cursor:]...)
			cursor = len(data)
		case consumed > 0:
			if len(forward) > 0 {
				out.Write(forward)
			}
			if len(reply) > 0 {
				replies = append(replies, reply)
			}
			cursor += consumed
		default:
			out.WriteByte(data[cursor])
			cursor++
		}
	}

	if len(r.pending) > maxQueryPendingBytes {
		out.Write(r.pending)
		r.pending = nil
	}

	return out.Bytes(), replies
}

func matchTerminalQuery(data []byte, snapshot func() termstate.Snapshot, allowCursorQuery func() bool) (consumed int, forward []byte, reply []byte, partial bool) {
	if len(data) == 0 || data[0] != 0x1b {
		return 0, nil, nil, false
	}
	if len(data) == 1 {
		return 0, nil, nil, true
	}

	switch data[1] {
	case '[':
		return matchCSIQuery(data, snapshot, allowCursorQuery)
	case ']':
		return matchOSCQuery(data)
	default:
		return 0, nil, nil, false
	}
}

func matchCSIQuery(data []byte, snapshot func() termstate.Snapshot, allowCursorQuery func() bool) (int, []byte, []byte, bool) {
	end := -1
	for i := 2; i < len(data); i++ {
		if data[i] >= 0x40 && data[i] <= 0x7e {
			end = i
			break
		}
	}
	if end == -1 {
		return 0, nil, nil, true
	}

	seq := data[:end+1]
	switch string(seq) {
	case "\x1b[>c":
		return len(seq), nil, []byte(defaultDA2Response), false
	case "\x1b[6n":
		if allowCursorQuery != nil && allowCursorQuery() {
			s := snapshot()
			row, col := s.CursorRow, s.CursorCol
			if row < 1 {
				row = 1
			}
			if col < 1 {
				col = 1
			}
			return len(seq), nil, []byte(cursorPositionReply(row, col)), false
		}
		return len(seq), seq, nil, false
	default:
		return len(seq), seq, nil, false
	}
}

func cursorPositionReply(row, col int) string {
	return "\x1b[" + itoa(row) + ";" + itoa(col) + "R"
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + (v % 10))
		v /= 10
	}
	return string(buf[i:])
}

func matchOSCQuery(data []byte) (int, []byte, []byte, bool) {
	end := -1
	terminatorLen := 0
	for i := 2; i < len(data); i++ {
		switch data[i] {
		case 0x07:
			end = i
			terminatorLen = 1
		case 0x1b:
			if i+1 >= len(data) {
				return 0, nil, nil, true
			}
			if data[i+1] == '\\' {
				end = i
				terminatorLen = 2
			}
		}
		if end != -1 {
			break
		}
	}
	if end == -1 {
		return 0, nil, nil, true
	}

	seq := data[:end+terminatorLen]
	switch string(seq) {
	case "\x1b]10;?\x07", "\x1b]10;?\x1b\\":
		return len(seq), nil, []byte(defaultForegroundReply), false
	case "\x1b]11;?\x07", "\x1b]11;?\x1b\\":
		return len(seq), nil, []byte(defaultBackgroundReply), false
	default:
		return len(seq), seq, nil, false
	}
}
