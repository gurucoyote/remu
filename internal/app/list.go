package app

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/esar/tools/go/ptyshare/internal/session"
)

func newListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List sessions",
		RunE: func(cmd *cobra.Command, args []string) error {
			baseDir, err := session.DefaultBaseDir()
			if err != nil {
				return err
			}
			names, err := session.ListSessionNames(baseDir)
			if err != nil {
				return err
			}
			if len(names) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "(no sessions)")
				return err
			}
			for _, name := range names {
				paths, err := session.ResolvePaths(name)
				if err != nil {
					return err
				}
				meta, err := session.ReadMetadata(paths.MetaPath)
				if err != nil {
					continue
				}
				status := "stopped"
				running, err := session.SessionRunning(paths, name)
				if err == nil && running {
					status = "running"
				}
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\tpid=%d\tbytes=%d\n", name, status, meta.PID, meta.BytesRecorded); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
