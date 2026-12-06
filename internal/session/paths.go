package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const toolName = "remu"

// ErrInvalidSessionName marks a name that would leave the session tree. Callers
// map it to a usage error: the name is wrong, not the session missing.
var ErrInvalidSessionName = errors.New("invalid session name")

// ValidateSessionName keeps a session inside its own directory. Without it a
// name like ../ausbruch writes and, through rm's RemoveAll, deletes outside the
// cache tree, and names with a slash are invisible to list and prune.
func ValidateSessionName(name string) error {
	if name == "" || name == "." || name == ".." ||
		strings.ContainsRune(name, '/') || strings.ContainsRune(name, 0) {
		return fmt.Errorf("%w: %q is not a plain name; letters, digits, dots and dashes without a slash", ErrInvalidSessionName, name)
	}
	if len(name) > 64 {
		return fmt.Errorf("%w: %q is longer than 64 bytes; the socket path limit is 107 bytes", ErrInvalidSessionName, name)
	}
	return nil
}

type Paths struct {
	BaseDir    string
	SessionDir string
	SocketPath string
	RecordPath string
	EventsPath string
	MetaPath   string
}

// socketOverride holds the address a command was pointed at with --socket or
// REMU_SOCKET. It is process-wide because one remu process runs one command;
// the zero value means "resolve from the cache dir". Tests leave it empty and
// use ResolvePathsWith instead.
var socketOverride string

// SetSocketOverride points every later ResolvePaths at socketPath. An empty
// string restores the cache-dir default.
func SetSocketOverride(socketPath string) {
	if socketPath == "" {
		socketOverride = ""
		return
	}
	socketOverride = filepath.Clean(socketPath)
}

// SocketOverride reports the address set by SetSocketOverride.
func SocketOverride() string { return socketOverride }

func DefaultBaseDir() (string, error) {
	// A harness may run without HOME (bare userland, chroot), where UserCacheDir
	// fails. REMU_CACHE_HOME names the base explicitly; it is the same directory
	// XDG_CACHE_HOME would be.
	if base := os.Getenv("REMU_CACHE_HOME"); base != "" {
		return filepath.Join(base, toolName, "sessions"), nil
	}
	// Go reads XDG_CACHE_HOME on Linux only; naming it explicitly keeps the
	// same base on macOS, where a session would otherwise land in
	// ~/Library/Caches with a path long enough to break the socket limit.
	if base := os.Getenv("XDG_CACHE_HOME"); base != "" {
		return filepath.Join(base, toolName, "sessions"), nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache dir (set REMU_CACHE_HOME to name one): %w", err)
	}
	return filepath.Join(base, toolName, "sessions"), nil
}

// ResolvePaths resolves a session inside the cache tree, or at the address set
// by SetSocketOverride.
func ResolvePaths(sessionName string) (Paths, error) {
	return ResolvePathsWith(sessionName, socketOverride)
}

// DaemonLogTail returns the last non-empty line of the daemon log, so a failed
// start can say why the daemon died instead of only that no socket appeared.
func DaemonLogTail(paths Paths) string {
	data, err := os.ReadFile(filepath.Join(paths.SessionDir, "daemon.log"))
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, line := range slices.Backward(lines) {
		if line := strings.TrimSpace(line); line != "" {
			return strings.TrimPrefix(line, "remu: ")
		}
	}
	return ""
}

// ResolvePathsWith resolves a session whose control socket lives at socketPath.
// The other files sit next to the socket, so a forwarded socket needs nothing
// else to be pointed at. An empty socketPath keeps the cache-dir layout.
func ResolvePathsWith(sessionName, socketPath string) (Paths, error) {
	if err := ValidateSessionName(sessionName); err != nil {
		return Paths{}, err
	}
	if socketPath != "" {
		socketPath = filepath.Clean(socketPath)
		sessionDir := filepath.Dir(socketPath)
		return Paths{
			BaseDir:    filepath.Dir(sessionDir),
			SessionDir: sessionDir,
			SocketPath: socketPath,
			RecordPath: filepath.Join(sessionDir, "stream.rec"),
			EventsPath: filepath.Join(sessionDir, "events.jsonl"),
			MetaPath:   filepath.Join(sessionDir, "session.json"),
		}, nil
	}

	base, err := DefaultBaseDir()
	if err != nil {
		return Paths{}, err
	}
	sessionDir := filepath.Join(base, sessionName)
	return Paths{
		BaseDir:    base,
		SessionDir: sessionDir,
		SocketPath: filepath.Join(sessionDir, "control.sock"),
		RecordPath: filepath.Join(sessionDir, "stream.rec"),
		EventsPath: filepath.Join(sessionDir, "events.jsonl"),
		MetaPath:   filepath.Join(sessionDir, "session.json"),
	}, nil
}
