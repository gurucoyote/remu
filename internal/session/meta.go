package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type Metadata struct {
	Name          string     `json:"name"`
	PID           int        `json:"pid"`
	Running       bool       `json:"running"`
	SocketPath    string     `json:"socket_path"`
	RecordPath    string     `json:"record_path"`
	Rows          int        `json:"rows"`
	Cols          int        `json:"cols"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	Command       []string   `json:"command,omitempty"`
	NoPrompt      bool       `json:"no_prompt,omitempty"`
	BytesRecorded int64      `json:"bytes_recorded"`
}

func EnsureDir(path string) error {
	return os.MkdirAll(path, 0o700)
}

func WriteMetadata(path string, meta Metadata) error {
	if err := EnsureDir(filepath.Dir(path)); err != nil {
		return err
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal metadata: %w", err)
	}
	return os.WriteFile(path, data, 0o600)
}

func ReadMetadata(path string) (Metadata, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Metadata{}, err
	}
	var meta Metadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return Metadata{}, fmt.Errorf("unmarshal metadata: %w", err)
	}
	return meta, nil
}

func ListSessionNames(baseDir string) ([]string, error) {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func SessionRunning(paths Paths, sessionName string) (bool, error) {
	if state, err := QueryStatus(paths, sessionName); err == nil {
		return state.Running, nil
	}
	meta, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		return false, err
	}
	if meta.Running && isStaleStoppedSession(paths, meta) {
		now := time.Now()
		meta.Running = false
		if meta.EndedAt == nil {
			meta.EndedAt = &now
		}
		_ = WriteMetadata(paths.MetaPath, meta)
		return false, nil
	}
	return meta.Running, nil
}

func isStaleStoppedSession(paths Paths, meta Metadata) bool {
	if _, err := os.Stat(paths.SocketPath); err != nil {
		return true
	}
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return true
	}
	_ = conn.Close()
	return false
}

func ClearSessionRecord(paths Paths) error {
	meta, err := ReadMetadata(paths.MetaPath)
	if err != nil {
		return err
	}
	if err := os.Remove(paths.RecordPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	meta.BytesRecorded = 0
	return WriteMetadata(paths.MetaPath, meta)
}

func RemoveSession(paths Paths) error {
	return os.RemoveAll(paths.SessionDir)
}
