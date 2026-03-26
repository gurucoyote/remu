package app

import (
	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newDaemonCmd() *cobra.Command {
	var noPrompt bool

	cmd := &cobra.Command{
		Use:    "daemon <session> [cmd...]",
		Short:  "Run the hidden session daemon",
		Hidden: true,
		Args:   requireSessionArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			return session.RunDaemon(session.Config{
				Name:     args[0],
				Command:  args[1:],
				NoPrompt: noPrompt,
			})
		},
	}
	cmd.Flags().BoolVar(&noPrompt, "no-prompt", false, "disable automatic prompt marker injection")
	return cmd
}
