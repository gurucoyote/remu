package app

import (
	"path/filepath"
	"strings"
)

// ArgsForProgram maps the name a program was started as onto remu's command
// tree. A symlink or copy called tmux or screen speaks that spelling, so a
// script that calls tmux keeps working without a wrapper script.
func ArgsForProgram(program string, args []string) []string {
	switch strings.TrimSuffix(filepath.Base(program), ".exe") {
	case "tmux":
		return append([]string{"tmux"}, args...)
	case "screen":
		return append([]string{"screen-compat"}, args...)
	}
	return args
}
