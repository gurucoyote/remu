package session

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"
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

// explainDialFailure names the real reason a socket does not answer. "dial unix
// ... connection refused" tells neither a human nor an agent what to do; "the
// daemon is gone" plus the command that cleans up does.
func explainDialFailure(sessionName string, paths Paths, err error) error {
	refused := errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) || errors.Is(err, os.ErrNotExist)
	if !refused {
		return fmt.Errorf("dial session %q: %w", sessionName, err)
	}
	if meta, metaErr := ReadMetadata(paths.MetaPath); metaErr == nil && meta.DaemonGone() {
		return &StoppedError{Message: fmt.Sprintf(
			"session %q: the daemon is gone (pid %d), the socket answers nothing; remove the leftovers with remu rm %s",
			sessionName, meta.DaemonPID, sessionName)}
	}
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, os.ErrNotExist) {
		return &StoppedError{Message: fmt.Sprintf(
			"session %q is not running and has no socket at %s", sessionName, paths.SocketPath)}
	}
	return fmt.Errorf("dial session %q: %w", sessionName, err)
}
