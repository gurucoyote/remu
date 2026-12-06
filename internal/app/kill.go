package app

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func newKillCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "kill [session]",
		Short: "Stop a session",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionArg, err := resolveSessionArg(args)
			if err != nil {
				return err
			}
			targets, err := expandSessionPattern(sessionArg)
			if err != nil {
				return err
			}
			// Keep the errors themselves: joining plain strings would lose the
			// sentinel that maps to the exit code.
			var failures []error
			for _, sessionName := range targets {
				if err := killOneSession(cmd, sessionName); err != nil {
					failures = append(failures, err)
				}
			}
			if len(failures) == 1 {
				return failures[0]
			}
			if len(failures) > 1 {
				return errors.Join(failures...)
			}
			return nil
		},
	}
}

func killOneSession(cmd *cobra.Command, sessionName string) error {
	paths, err := session.ResolvePaths(sessionName)
	if err != nil {
		return err
	}
	running, err := session.SessionRunning(paths, sessionName)
	if err != nil {
		// kill needs a pid, and the pid lives only on the host that started the
		// session; a forwarded socket carries no metadata with it.
		return fmt.Errorf("%w: %s has no metadata at %s; kill must run where the daemon runs", session.ErrSessionNotRunning, sessionName, paths.MetaPath)
	}
	if !running {
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "session %q already stopped\n", sessionName)
		return err
	}
	meta, err := session.ReadMetadata(paths.MetaPath)
	if err != nil {
		// kill needs a pid, and the pid lives only on the host that started the
		// session; a forwarded socket carries no metadata with it.
		return fmt.Errorf("%w: %s has no metadata at %s; kill must run where the daemon runs", session.ErrSessionNotRunning, sessionName, paths.MetaPath)
	}
	// Ask the daemon first. It owns the child group and, in library mode, runs
	// inside the caller's process, where no signal may be sent.
	if meta.DaemonPID != os.Getpid() {
		if err := session.StopSession(paths, sessionName, 3*time.Second); err == nil {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "session %q stopped\n", sessionName)
			return err
		}
	}

	// Stop the child and everything it started first: a grandchild that keeps
	// the PTY open would otherwise leave the daemon waiting.
	if meta.PID > 0 {
		if err := syscall.Kill(-meta.PID, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
			return err
		}
	}
	if waitForStopped(paths, sessionName, 3*time.Second) {
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "session %q stopped\n", sessionName)
		return err
	}

	// Still alive: the held case (child gone, daemon stays) or a child that
	// ignored SIGTERM. Ask the daemon to shut down; its shutdown ends the group.
	daemonPID := meta.DaemonPID
	if daemonPID == 0 {
		daemonPID = meta.PID
	}
	// A daemon started inside this process (tests run RunDaemon in a goroutine)
	// must never be signalled with its own pid: that would kill the caller.
	inProcess := daemonPID == os.Getpid()
	if !inProcess && daemonPID > 0 {
		if err := syscall.Kill(daemonPID, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
			return err
		}
	}
	if waitForStopped(paths, sessionName, 3*time.Second) {
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "session %q stopped\n", sessionName)
		return err
	}
	if meta.PID > 0 {
		_ = syscall.Kill(-meta.PID, syscall.SIGKILL)
	}
	if !inProcess && daemonPID > 0 {
		_ = syscall.Kill(daemonPID, syscall.SIGKILL)
	}
	if waitForStopped(paths, sessionName, 2*time.Second) {
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "session %q killed\n", sessionName)
		return err
	}
	return fmt.Errorf("session %q is still running after kill attempt", sessionName)
}

func waitForStopped(paths session.Paths, sessionName string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if state, err := session.QueryStatus(paths, sessionName); err == nil {
			if !state.Running {
				return true
			}
		} else if meta, err := session.ReadMetadata(paths.MetaPath); err == nil {
			if !meta.Running {
				return true
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}
