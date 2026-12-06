//go:build darwin

package session

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// szomb is the Darwin process state for a zombie. x/sys does not export it.
const szomb = 5

// DaemonAlive asks the kernel for the process state instead of sending signal
// 0, because a zombie accepts signal 0 and looks like a running session.
func DaemonAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err == nil {
		return kp.Proc.P_stat != szomb
	}
	if errErrno, ok := err.(unix.Errno); ok {
		switch errErrno {
		case unix.ESRCH, unix.ENOENT:
			return false
		}
	}
	// The process exists but the kernel refused the query (another user's
	// process): signal 0 is the best answer left.
	signalErr := syscall.Kill(pid, 0)
	return signalErr == nil || signalErr == syscall.EPERM
}
