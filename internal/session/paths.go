package session

import (
	"fmt"
	"os"
	"path/filepath"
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

func DefaultBaseDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache dir: %w", err)
	}
	return filepath.Join(base, toolName, "sessions"), nil
}

func ResolvePaths(sessionName string) (Paths, error) {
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
