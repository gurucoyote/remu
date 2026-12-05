package app

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

func newListCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List sessions",
		Long: "Prints one line per session. With --json it prints the versioned\n" +
			"schema from planning/agent-json-v1.md.",
		RunE: func(cmd *cobra.Command, args []string) error {
			baseDir, err := session.DefaultBaseDir()
			if err != nil {
				return err
			}
			names, err := session.ListSessionNames(baseDir)
			if err != nil {
				return err
			}

			infos := make([]protocol.SessionInfo, 0, len(names))
			for _, name := range names {
				paths, err := session.ResolvePaths(name)
				if err != nil {
					return err
				}
				meta, err := session.ReadMetadata(paths.MetaPath)
				if err != nil {
					continue
				}
				infos = append(infos, buildSessionInfo(name, meta, nil))
			}

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(protocol.SessionList{
					Version:  protocol.SessionInfoVersion,
					Sessions: infos,
				})
			}

			if len(infos) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "(no sessions)")
				return err
			}
			for _, info := range infos {
				state := "stopped"
				if info.Running && info.Held {
					state = "held"
				} else if info.Running {
					state = "running"
				}
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\tpid=%d\tbytes=%d\n", info.Session, state, info.PID, info.BytesRecorded); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the versioned session schema")
	return cmd
}
