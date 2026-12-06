//go:build !linux && !darwin

package session

import "syscall"

// DaemonAlive falls back to a signal probe where /proc is missing. It cannot
// see zombies (they accept signal 0), which only matters on a platform whose
// daemon is not reaped; Linux, where remu runs in practice, reads /proc.
func DaemonAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
