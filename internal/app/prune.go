package app

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/gurucoyote/remu/internal/session"
)

// Prune is the everyday cleanup: a crashed daemon leaves its folder, its
// sockets and its recording behind, and nothing else would ever remove them.
func newPruneCmd() *cobra.Command {
	var (
		dryRun bool
		older  time.Duration
	)

	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Remove leftovers of sessions whose daemon is gone",
		Long: "Removes the folder of every session whose daemon no longer runs.\n\n" +
			"Sessions with a live daemon are never touched, so a held session and a\n" +
			"running one both survive. --older limits the pass to sessions that ended\n" +
			"(or started, when they never ended) at least that long ago, and --dry-run\n" +
			"prints what would go without removing anything.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			baseDir, err := session.DefaultBaseDir()
			if err != nil {
				return err
			}
			if override := session.SocketOverride(); override != "" {
				return usageError("prune looks at session folders; a forwarded socket has none")
			}
			names, err := session.ListSessionNames(baseDir)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			removed := 0
			for _, name := range names {
				paths, err := session.ResolvePaths(name)
				if err != nil {
					return err
				}
				meta, err := session.ReadMetadata(paths.MetaPath)
				if err != nil {
					// No metadata: either a folder that is already half gone or a
					// forwarded socket. Neither is ours to delete here.
					continue
				}
				if !meta.DaemonGone() {
					continue
				}
				if older > 0 {
					reference := meta.StartedAt
					if meta.EndedAt != nil {
						reference = *meta.EndedAt
					}
					if time.Since(reference) < older {
						continue
					}
				}
				if dryRun {
					if _, err := fmt.Fprintf(out, "would remove %s (daemon %d is gone)\n", name, meta.DaemonPID); err != nil {
						return err
					}
					removed++
					continue
				}
				if err := os.RemoveAll(paths.SessionDir); err != nil {
					return fmt.Errorf("remove session %q: %w", name, err)
				}
				if _, err := fmt.Fprintf(out, "removed %s (daemon %d was gone)\n", name, meta.DaemonPID); err != nil {
					return err
				}
				removed++
			}
			if removed == 0 {
				_, err := fmt.Fprintln(out, "nothing to prune")
				return err
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would be removed")
	cmd.Flags().DurationVar(&older, "older", 0, "only sessions older than this (for example 24h)")
	return cmd
}
