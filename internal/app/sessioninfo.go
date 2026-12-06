package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

// buildSessionInfo merges the metadata file with a live status, if one exists.
// live may be nil for a session whose daemon is gone.
func buildSessionInfo(name string, meta session.Metadata, live *protocol.Status) protocol.SessionInfo {
	info := protocol.SessionInfo{
		Version:       protocol.SessionInfoVersion,
		Session:       name,
		Running:       meta.Running,
		Held:          meta.Held,
		PID:           meta.PID,
		Rows:          meta.Rows,
		Cols:          meta.Cols,
		Command:       meta.Command,
		StartedAt:     meta.StartedAt,
		EndedAt:       meta.EndedAt,
		ExitCode:      meta.ExitCode,
		BytesRecorded: meta.BytesRecorded,
		RecordPath:    meta.RecordPath,
		Recording:     meta.Recording,
		LastInputFrom: meta.LastInputFrom,
		LastInputAt:   meta.LastInputAt,
	}
	if live == nil && meta.DaemonGone() {
		// The files outlived the process: say so instead of repeating the last
		// "running" the metadata ever saw.
		info.Running = false
		info.DaemonGone = true
	}
	if live != nil {
		info.Running = live.Running
		info.Held = live.Held
		info.PID = live.PID
		info.Rows = live.Rows
		info.Cols = live.Cols
		info.Controller = live.ControllerClientID
		info.StartedAt = live.StartedAt
		info.EndedAt = live.EndedAt
		info.BytesRecorded = live.BytesRecorded
		info.Recording = live.Recording
		info.ExitCode = live.ExitCode
		if len(live.Command) > 0 {
			info.Command = live.Command
		}
		info.LastInputFrom = live.LastInputFrom
		info.LastInputAt = live.LastInputAt
		if live.RecordPath != "" {
			info.RecordPath = live.RecordPath
		}
		for _, client := range live.Clients {
			info.Clients = append(info.Clients, client.ID)
		}
	}
	return info
}

// sessionInfoText is the human form: one fact per clause, no JSON punctuation.
func sessionInfoText(info protocol.SessionInfo) string {
	state := "stopped"
	switch {
	case info.DaemonGone:
		state = "dead"
	case info.Running && info.Held:
		state = "held"
	case info.Running:
		state = "running"
	}

	parts := []string{fmt.Sprintf("%s: %s", info.Session, state)}
	if info.DaemonGone {
		parts = append(parts, "daemon gone, remove it with remu rm "+info.Session)
	}
	parts = append(parts, fmt.Sprintf("pid %d", info.PID))
	parts = append(parts, fmt.Sprintf("%dx%d", info.Cols, info.Rows))
	if info.Controller != "" {
		parts = append(parts, "controller "+info.Controller)
	}
	if len(info.Clients) > 0 {
		parts = append(parts, fmt.Sprintf("%d attached", len(info.Clients)))
	}
	if info.LastInputFrom != "" {
		parts = append(parts, "last input from "+info.LastInputFrom)
	}
	if info.Held && info.ExitCode != nil {
		parts = append(parts, fmt.Sprintf("child exited with %d", *info.ExitCode))
	}
	if !info.Running && info.ExitCode != nil && !info.Held {
		parts = append(parts, fmt.Sprintf("exit code %d", *info.ExitCode))
	}
	if !info.Running && info.EndedAt != nil {
		parts = append(parts, "ended "+formatSessionTime(*info.EndedAt))
	}
	parts = append(parts, recordingText(info))
	return strings.Join(parts, ", ")
}

// recordingText says whether bytes are being written right now, and how much is
// kept when nothing is being written any more.
func recordingText(info protocol.SessionInfo) string {
	switch {
	case info.Recording:
		return "recording, " + formatBytes(info.BytesRecorded)
	case info.BytesRecorded > 0:
		return "not recording, " + formatBytes(info.BytesRecorded) + " kept"
	default:
		return "not recording"
	}
}

func formatSessionTime(t time.Time) string {
	return t.Format("2006-01-02 15:04:05")
}

// formatBytes prints decimal units, the way sizes are read aloud.
func formatBytes(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	value := float64(n)
	units := []string{"KB", "MB", "GB"}
	for _, name := range units {
		value /= unit
		if value < unit {
			return fmt.Sprintf("%.1f %s", value, name)
		}
	}
	return fmt.Sprintf("%.1f TB", value)
}
