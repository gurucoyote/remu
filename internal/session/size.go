package session

import (
	"github.com/gurucoyote/remu/internal/protocol"
	"golang.org/x/term"
)

func CurrentTerminalSize() (protocol.Size, error) {
	width, height, err := term.GetSize(1)
	if err != nil {
		return protocol.Size{}, err
	}
	return protocol.Size{Rows: height, Cols: width}, nil
}
