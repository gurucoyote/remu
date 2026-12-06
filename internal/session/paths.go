package session

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const toolName = "remu"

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
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache dir: %w", err)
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
