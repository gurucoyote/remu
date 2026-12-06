package session

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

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
