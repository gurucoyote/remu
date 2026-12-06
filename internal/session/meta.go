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
	Name       string `json:"name"`
	PID        int    `json:"pid"`
	Running    bool   `json:"running"`
	SocketPath string `json:"socket_path"`
	RecordPath string `json:"record_path"`
	// Recording is the state the daemon reported last. A stopped session with
	// recording false has no screen to rebuild.
	Recording     bool       `json:"recording"`
	Rows          int        `json:"rows"`
	Cols          int        `json:"cols"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	Command       []string   `json:"command,omitempty"`
	NoPrompt      bool       `json:"no_prompt,omitempty"`
	BytesRecorded int64      `json:"bytes_recorded"`
	ExitCode      *int       `json:"exit_code,omitempty"`
	// Held marks a session whose child ended but whose daemon stays alive on
	// purpose (`start --hold`), keeping the last screen readable.
	Held bool `json:"held,omitempty"`
	// DaemonPID is the process that owns the socket. PID is the child, which is
	// dead in a held session, so kill needs the daemon's own pid.
	DaemonPID int `json:"daemon_pid,omitempty"`
	// LastInputFrom and LastInputAt mark the last write into the PTY.
	LastInputFrom string     `json:"last_input_from,omitempty"`
	LastInputAt   *time.Time `json:"last_input_at,omitempty"`
}

// DaemonGone reports whether the metadata names a daemon that no longer runs.
// That is the crash case: the files are still there, the socket is not.
func (m Metadata) DaemonGone() bool {
	if m.DaemonPID <= 0 {
		return false
	}
	return !DaemonAlive(m.DaemonPID)
}

func EnsureDir(path string) error {
	return os.MkdirAll(path, 0o700)
}

// WriteMetadata replaces the metadata file atomically: the JSON is written to
// a sibling temp file and renamed over the target, so a concurrent reader
// never sees a half-written document (PID 0 would make kill stop nothing).
func WriteMetadata(path string, meta Metadata) error {
	if err := EnsureDir(filepath.Dir(path)); err != nil {
		return err
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal metadata: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".session-*.json")
	if err != nil {
		return fmt.Errorf("create metadata temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write metadata temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close metadata temp file: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return fmt.Errorf("chmod metadata temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace metadata file: %w", err)
	}
	return nil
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
		if os.IsNotExist(err) {
			return fmt.Errorf("%w: no session at %s; clear works only on a session that exists", ErrSessionNotRunning, paths.SessionDir)
		}
		return err
	}
	if err := os.Remove(paths.RecordPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	// The events point into the recording; leaving them behind makes every later
	// read fail on a missing or wrong stream.
	if err := os.Remove(paths.EventsPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	meta.BytesRecorded = 0
	return WriteMetadata(paths.MetaPath, meta)
}

func RemoveSession(paths Paths) error {
	return os.RemoveAll(paths.SessionDir)
}
