package app

import (
	"errors"
	"fmt"

	"github.com/gurucoyote/remu/internal/session"
)

// ExitCodeUsage is the shell status for a malformed send invocation.
const (
	ExitCodeUsage           = 2
	ExitCodeSessionMissing  = 3
	ExitCodeTimeout         = 4
	ExitCodeControllerClash = 5
)

// defaultRecordMax caps the recording at 64 MiB: a TUI redraw writes megabytes
// per second, and an uncapped file fills a disk before anyone notices.
const defaultRecordMax int64 = 64 << 20

// ErrWaitTimeout reports that a wait condition was not met in time.
var ErrWaitTimeout = errors.New("timed out waiting for condition")

// ExitError carries the shell exit status a command wants for a failure.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *ExitError) Unwrap() error { return e.Err }

func usageError(format string, args ...any) error {
	return &ExitError{Code: ExitCodeUsage, Err: fmt.Errorf(format, args...)}
}

// ExitCode maps an error returned by a command to a shell exit status.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		return exitErr.Code
	}
	switch {
	case errors.Is(err, ErrWaitTimeout):
		return ExitCodeTimeout
	case errors.Is(err, session.ErrInvalidSessionName):
		return ExitCodeUsage
	case errors.Is(err, session.ErrSessionNotRunning):
		return ExitCodeSessionMissing
	case errors.Is(err, session.ErrControllerConflict):
		return ExitCodeControllerClash
	default:
		return 1
	}
}
