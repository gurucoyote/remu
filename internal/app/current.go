package app

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// currentJSON is what `current --json` prints.
type currentJSON struct {
	Version int    `json:"version"`
	Session string `json:"session"`
}

func newCurrentCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "current",
		Short: "Print the current shared session name",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := os.Getenv("REMU_SESSION")
			if name == "" {
				return fmt.Errorf("not inside a remu session")
			}
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(currentJSON{Version: 1, Session: name})
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), name)
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print version and session as JSON")
	return cmd
}
