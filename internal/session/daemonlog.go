package session

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// daemonLogMaxBytes bounds daemon.log before it is rotated. The daemon writes
// only on a failed recording write and at the recording cap, so this bound is
// reached after months; it exists so a daemon that runs for weeks cannot fill
// a disk, not because the log is expected to be busy.
const daemonLogMaxBytes int64 = 256 << 10

// daemonLog is the writer the daemon logs through. The daemon owns the file, so
// the writer can swap it under a mutex: mark the old file, rename it to
// daemon.log.1, reopen. Rotation has to happen inside the process that holds
// the descriptor - renaming from outside leaves the daemon writing into the
// renamed inode, and dup2 is no option because in library mode the daemon is a
// goroutine in the harness process, whose fd 1/2 belong to the harness.
//
// Anything that does not go through this writer (a panic, a library writing to
// os.Stderr directly) still lands on fd 2 and therefore in daemon.log.1 after
// a rotation. That is accepted: the daemon only panics when it is already gone.
type daemonLog struct {
	mu   sync.Mutex
	path string
	max  int64
	file *os.File
}

func openDaemonLog(path string, max int64) (*daemonLog, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &daemonLog{path: path, max: max, file: f}, nil
}

// Write rotates before appending when this write would cross the bound, so the
// rotated file exceeds max by at most one write. A failed rotation keeps the
// current file: losing a log line because the rename failed would hide the very
// failure the line was about.
func (l *daemonLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return 0, os.ErrClosed
	}
	if info, err := l.file.Stat(); err == nil && info.Size()+int64(len(p)) > l.max {
		l.rotate(info.Size())
	}
	if l.file == nil {
		return 0, os.ErrClosed
	}
	return l.file.Write(p)
}

// rotate closes the bound and starts a new file. The caller holds the mutex.
func (l *daemonLog) rotate(size int64) {
	marker := fmt.Sprintf("remu: log rotated at %d bytes, %s\n", size, time.Now().Format(time.RFC3339))
	_, _ = l.file.WriteString(marker)
	// The descriptor keeps pointing at the renamed file until Close, which is
	// what makes the rename safe here: no line can fall between rename and
	// reopen.
	if err := os.Rename(l.path, l.path+".1"); err != nil {
		return
	}
	_ = l.file.Close()
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		l.file = nil
		return
	}
	l.file = f
}

func (l *daemonLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

// daemonLogWriter is where the daemon's own diagnosis goes. Without a log file
// (an unwritable session dir) it falls back to stderr, so a logging problem
// never hides the session.
func (rt *runtime) daemonLogWriter() io.Writer {
	if rt.logFile != nil {
		return rt.logFile
	}
	return os.Stderr
}
