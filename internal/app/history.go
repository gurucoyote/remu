package app

import (
	"os"
	"strconv"
	"strings"

	"github.com/gurucoyote/remu/internal/termstate"
)

// historyEnv names the ring size the screen model keeps. It is an environment
// variable and not a flag so the session, the daemon it spawns and every later
// reader agree without repeating the value on each call.
const historyEnv = "REMU_HISTORY"

// historyLines resolves the ring size. Unset or empty means the default; a
// value that is not a non-negative number is a bad invocation, not a silent
// fallback to a number nobody asked for.
func historyLines() (int, error) {
	raw, ok := os.LookupEnv(historyEnv)
	if !ok || strings.TrimSpace(raw) == "" {
		return termstate.DefaultHistoryLines, nil
	}
	lines, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || lines < 0 {
		return 0, usageError("%s must be a non-negative number of lines, got %q", historyEnv, raw)
	}
	return lines, nil
}
