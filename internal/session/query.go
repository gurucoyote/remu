package session

import (
	"bytes"
	"strings"
)

const (
	// defaultDA1Response answers "what terminal are you": VT220 with ANSI colour,
	// which is what most TUIs accept as good enough.
	defaultDA1Response     = "\x1b[?62;22c"
	defaultDA2Response     = "\x1b[>0;115;0c"
	defaultForegroundReply = "\x1b]10;rgb:ffff/ffff/ffff\x07"
	defaultBackgroundReply = "\x1b]11;rgb:0000/0000/0000\x07"
	maxQueryPendingBytes   = 64
)

type terminalQueryResponder struct {
	pending []byte
}

func (r *terminalQueryResponder) Process(chunk []byte) ([]byte, [][]byte) {
	if len(chunk) == 0 && len(r.pending) == 0 {
		return nil, nil
	}

	data := append(append([]byte(nil), r.pending...), chunk...)
	r.pending = nil

	var out bytes.Buffer
	var replies [][]byte
	cursor := 0

	for cursor < len(data) {
		consumed, forward, reply, partial := filterTerminalQuery(data[cursor:])
		switch {
		case partial:
			r.pending = append(r.pending[:0], data[cursor:]...)
			cursor = len(data)
		case consumed > 0:
			// A lone ESC that was forwarded as text would merge with the text
			// that follows the swallowed query and read as a new query to the
			// viewer's terminal (fuzz case: ESC ESC [ c [ c). Drop that stray
			// ESC: on its own it draws nothing.
			if buffered := out.Bytes(); len(buffered) > 0 && buffered[len(buffered)-1] == 0x1b {
				out.Truncate(len(buffered) - 1)
			}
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

func filterTerminalQuery(data []byte) (consumed int, forward []byte, reply []byte, partial bool) {
	if len(data) == 0 || data[0] != 0x1b {
		return 0, nil, nil, false
	}
	if len(data) == 1 {
		return 0, nil, nil, true
	}

	switch data[1] {
	case '[':
		return filterCSIQuery(data)
	case ']':
		return filterOSCQuery(data)
	default:
		return 0, nil, nil, false
	}
}

func filterCSIQuery(data []byte) (int, []byte, []byte, bool) {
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
	if reply, ok := modeReportReply(string(seq)); ok {
		return len(seq), nil, reply, false
	}
	switch string(seq) {
	case "\x1b[>c":
		return len(seq), nil, []byte(defaultDA2Response), false
	case "\x1b[c", "\x1b[0c":
		return len(seq), nil, []byte(defaultDA1Response), false
	case "\x1b[18t", "\x1b[14t":
		// Size queries are answered by the screen model: it knows its own
		// geometry, so a resize needs no second source. The filter only keeps the
		// question away from clients, which would otherwise answer as well.
		return len(seq), nil, nil, false
	case "\x1b[6n":
		// The cursor position is answered by the rendered-screen model, always
		// and only there: one truth, whether or not a client is attached. The
		// query itself never reaches a client, so no terminal answers twice.
		return len(seq), nil, nil, false
	default:
		return len(seq), seq, nil, false
	}
}

func filterOSCQuery(data []byte) (int, []byte, []byte, bool) {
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

// modeReportReply answers DECRQM (CSI ?<n>$p) with "mode not recognised". A TUI
// that asks and gets nothing may wait; "not recognised" lets it fall back.
func modeReportReply(seq string) ([]byte, bool) {
	if !strings.HasPrefix(seq, "\x1b[?") || !strings.HasSuffix(seq, "$p") {
		return nil, false
	}
	digits := seq[len("\x1b[?") : len(seq)-len("$p")]
	if digits == "" {
		return nil, false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return nil, false
		}
	}
	return []byte("\x1b[?" + digits + ";0$y"), true
}
