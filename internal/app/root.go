package app

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "remu",
		Short:         "Shared PTY/session prototype",
		Long:          "remu is a Go prototype for shared PTY sessions with explicit handoff and durable replay.",
		Args:          cobra.ArbitraryArgs,
		Version:       versionDetail(),
		RunE:          runAttachOrCreate,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &ExitError{Code: ExitCodeUsage, Err: err}
	})

	// One address for every command: a forwarded socket is the whole session as
	// far as a client is concerned. The flag wins over the environment.
	cmd.PersistentFlags().String("socket", "", "control socket path (default: cache dir; also REMU_SOCKET)")
	cmd.PersistentPreRunE = func(c *cobra.Command, _ []string) error {
		socketPath, err := c.Flags().GetString("socket")
		if err != nil {
			return err
		}
		if socketPath == "" {
			socketPath = os.Getenv("REMU_SOCKET")
		}
		session.SetSocketOverride(socketPath)
		return nil
	}

	cmd.AddCommand(
		newNewCmd(),
		newAttachCmd(),
		newStartCmd(),
		newSendCmd(),
		newWaitCmd(),
		newDaemonCmd(),
		newListCmd(),
		newStatusCmd(),
		newScreenCmd(),
		newDiffCmd(),
		newScreenLineCmd(),
		newScreenWordCmd(),
		newScreenSearchCmd(),
		newCurrentCmd(),
		newPromptCmd(),
		newControlCmd(),
		newAcquireCmd(),
		newClearCmd(),
		newRemoveCmd(),
		newPruneCmd(),
		newVersionCmd(),
		newDetachCmd(),
		newReleaseCmd(),
		newReplayCmd(),
		newKillCmd(),
		newTmuxCmd(),
		newExpectCmd(),
	)

	return cmd
}

func runAttachOrCreate(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return cmd.Help()
	}
	// A bare word here is a session name, not a command, so a typo looks like a
	// silent no-op. Say both readings and point at the help.
	return usageError("unknown command or session %q: there is no command with that name and no such session; run remu --help for the commands", args[0])
}

func requireSessionArg(_ *cobra.Command, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("session name is required")
	}
	return nil
}

func writeNotImplemented(cmd *cobra.Command, format string, args ...any) error {
	_, err := fmt.Fprintf(cmd.OutOrStdout(), format, args...)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), "not implemented yet")
	return err
}
