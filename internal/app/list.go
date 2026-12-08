package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

// sessionInfoName prefers the name the daemon reports: with --socket the folder
// name is just the directory the socket was forwarded into.
func sessionInfoName(fallback string, meta session.Metadata) string {
	if meta.Name != "" {
		return meta.Name
	}
	return fallback
}

func newListCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List sessions",
		Long: "Prints one line per session. With --json it prints the versioned\n" +
			"schema from planning/agent-json-v1.md.",
		RunE: func(cmd *cobra.Command, args []string) error {
			infos, err := collectSessionInfos()
			if err != nil {
				return err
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
				if info.DaemonGone {
					state = "dead"
				} else if info.Running && info.Held {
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

// collectSessionInfos reads the cache tree the way list does. The tmux and
// screen spellings share it, so the three lists cannot drift apart.
func collectSessionInfos() ([]protocol.SessionInfo, error) {
	baseDir, err := session.DefaultBaseDir()
	if err != nil {
		return nil, err
	}
	var names []string
	if override := session.SocketOverride(); override != "" {
		// A forwarded socket is one session, not a directory of them.
		baseDir = filepath.Dir(override)
		names = []string{filepath.Base(baseDir)}
	} else {
		names, err = session.ListSessionNames(baseDir)
		if err != nil {
			return nil, err
		}
	}

	infos := make([]protocol.SessionInfo, 0, len(names))
	for _, name := range names {
		paths, err := session.ResolvePaths(name)
		if err != nil {
			return nil, err
		}
		meta, err := session.ReadMetadata(paths.MetaPath)
		if err != nil {
			// Without metadata the daemon is the only witness: that is the
			// forwarded-socket case.
			if live, qerr := session.QueryStatus(paths, name); qerr == nil {
				infos = append(infos, buildSessionInfo(live.Name, session.Metadata{}, &live))
			}
			continue
		}
		infos = append(infos, buildSessionInfo(sessionInfoName(name, meta), meta, nil))
	}
	return infos, nil
}
