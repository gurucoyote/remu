package app

import (
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/spf13/cobra"
)

// buildVersion is the fallback; a release sets it with
// -ldflags "-X github.com/gurucoyote/remu/internal/app.buildVersion=1.2.3".
var buildVersion = "dev"

// versionDetail names the build a bug report should quote: the version baked in
// at build time, otherwise the module version, plus the VCS revision when the
// binary came from git and whether the tree had uncommitted changes.
func versionDetail() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return buildVersion
	}
	// The baked-in version wins: a release sets it from the tag, and the module
	// version of a local build is only a pseudo-version of the last commit.
	version := "dev"
	if buildVersion != "dev" {
		version = buildVersion
	} else if info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
	revision, dirty := "", false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
			if len(revision) > 12 {
				revision = revision[:12]
			}
		case "vcs.modified":
			dirty = setting.Value == "true"
		}
	}
	if revision == "" {
		return fmt.Sprintf("%s (%s/%s)", version, runtime.GOOS, runtime.GOARCH)
	}
	if dirty {
		return fmt.Sprintf("%s (%s/%s, %s, uncommitted changes)", version, runtime.GOOS, runtime.GOARCH, revision)
	}
	return fmt.Sprintf("%s (%s/%s, %s)", version, runtime.GOOS, runtime.GOARCH, revision)
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the remu version and build revision",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "remu %s\n", versionDetail())
			return err
		},
	}
}
