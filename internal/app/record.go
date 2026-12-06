package app

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

func newRecordCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "record <on|off|status> [session]",
		Short: "Switch the durable recording of a running session",
		Long: "Recording is off unless it was asked for: the stream holds everything the\n" +
			"child printed and everything typed into it, passwords included.\n\n" +
			"on starts writing from now on; off stops the bytes and leaves the live\n" +
			"session and its screen untouched. The gap is written as an event, so a\n" +
			"later replay says how much it never saw.",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) == 0 {
				return usageError("record needs on, off or status")
			}
			switch args[0] {
			case "on", "off", "status":
			default:
				return usageError("unknown record action %q: use on, off or status", args[0])
			}
			if len(args) > 2 {
				return usageError("record takes one action and at most one session name")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionName, err := resolveSessionArg(args[1:])
			if err != nil {
				return err
			}
			paths, err := session.ResolvePaths(sessionName)
			if err != nil {
				return err
			}
			if args[0] == "status" {
				status, err := session.QueryStatus(paths, sessionName)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "recording %s for %q, %s recorded\n",
					recordWord(status.Recording), sessionName, formatBytes(status.BytesRecorded))
				return err
			}
			resp, err := session.SetRecording(paths, sessionName, args[0] == "on")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "recording %s for %q, %s recorded\n",
				recordWord(resp.Recording), sessionName, formatBytes(resp.BytesRecorded))
			return err
		},
	}
	return cmd
}

func recordWord(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
