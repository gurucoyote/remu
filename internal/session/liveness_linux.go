//go:build linux

package session

import (
	"bytes"
	"os"
	"strconv"
)

// DaemonAlive reports whether pid still runs. A zombie counts as gone: the
// entry is still in the process table, but nothing owns the socket any more, so
// calling that session "running" would send an agent to wait for output that
// can never come.
func DaemonAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	// The state is the field after the parenthesised command name, which may
	// itself contain spaces and parentheses.
	end := bytes.LastIndexByte(data, ')')
	if end < 0 || end+2 >= len(data) {
		return false
	}
	switch data[end+2] {
	case 'Z', 'X', 'x':
		return false
	}
	return true
}
