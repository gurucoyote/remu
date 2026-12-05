package app

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func newCurrentCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "current",
		Short: "Print the current shared session name",
		RunE: func(cmd *cobra.Command, args []string) error {
			name := os.Getenv("REMU_SESSION")
			if name == "" {
				return fmt.Errorf("not inside a remu session")
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), name)
			return err
		},
	}
}
