package app

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remu",
		Short: "Share one terminal between a person and an agent",
		Long: "remu runs one real terminal session that a person and an agent share, " +
			"with explicit handoff, a rendered screen to measure, and durable recording and replay.",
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
		newRecordCmd(),
		newKillCmd(),
		newTmuxCmd(),
		newScreenCompatCmd(),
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
		return usageError("session name is required")
	}
	return nil
}
