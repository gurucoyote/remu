package app

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func newPromptCmd() *cobra.Command {
	var format string

	cmd := &cobra.Command{
		Use:   "prompt",
		Short: "Print a prompt marker for shared sessions",
		RunE: func(cmd *cobra.Command, args []string) error {
			name := os.Getenv("PTYSHARE_SESSION")
			if name == "" {
				return nil
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), format, name)
			return err
		},
	}

	cmd.Flags().StringVar(&format, "format", "[pty:%s] ", "printf-style format for the session marker")
	return cmd
}
