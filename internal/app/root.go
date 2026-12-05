package app

import (
	"fmt"

	"github.com/spf13/cobra"
)

func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "remu",
		Short:         "Shared PTY/session prototype",
		Long:          "remu is a Go prototype for shared PTY sessions with explicit handoff and durable replay.",
		Args:          cobra.ArbitraryArgs,
		RunE:          runAttachOrCreate,
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &ExitError{Code: ExitCodeUsage, Err: err}
	})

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
		newDetachCmd(),
		newReleaseCmd(),
		newReplayCmd(),
		newKillCmd(),
	)

	return cmd
}

func runAttachOrCreate(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return cmd.Help()
	}
	fmt.Fprintf(cmd.OutOrStdout(), "attach-or-create not implemented yet for session %q\n", args[0])
	return nil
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
