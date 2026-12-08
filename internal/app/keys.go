package app

import (
	"os"
	"strings"

	"github.com/gurucoyote/remu/internal/session"
)

// prefixEnv names the key that starts a remu command inside an attached
// terminal. It is the second of the two configuration variables; there is no
// config file.
const prefixEnv = "REMU_PREFIX"

// attachPrefix resolves REMU_PREFIX. Unset means Ctrl-G; a value that is not of
// the form C-x is a bad invocation rather than a silent fallback.
func attachPrefix() (byte, error) {
	raw, ok := os.LookupEnv(prefixEnv)
	if !ok || strings.TrimSpace(raw) == "" {
		return session.DefaultPrefix, nil
	}
	prefix, err := session.ParsePrefix(raw)
	if err != nil {
		return 0, usageError("%s: %v", prefixEnv, err)
	}
	return prefix, nil
}
