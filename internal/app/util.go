package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gurucoyote/remu/internal/protocol"
	"github.com/gurucoyote/remu/internal/session"
)

func chooseClientID(explicit string) string {
	if explicit != "" {
		return explicit
	}
	host, _ := os.Hostname()
	return fmt.Sprintf("%s-%d", host, time.Now().UnixNano())
}

func explicitClientID(id string) (string, error) {
	if id != "" {
		return id, nil
	}
	return "", fmt.Errorf("--client-id is required for this command")
}

func resolveSessionArg(args []string) (string, error) {
	if len(args) > 0 && args[0] != "" {
		return args[0], nil
	}
	if current := os.Getenv("REMU_SESSION"); current != "" {
		return current, nil
	}
	return "", usageError("session name is required unless REMU_SESSION is set")
}

func resolveControlTarget(state protocol.Status, explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}

	viewers := make([]string, 0, len(state.Clients))
	for _, client := range state.Clients {
		if client.Role == protocol.RoleViewer {
			viewers = append(viewers, client.ID)
		}
	}

	switch len(viewers) {
	case 0:
		if state.ControllerClientID != "" {
			return state.ControllerClientID, nil
		}
		return "", fmt.Errorf("no attached clients to promote")
	case 1:
		return viewers[0], nil
	default:
		if state.ControllerClientID == "" && state.LastControllerID != "" {
			candidates := make([]string, 0, len(viewers))
			for _, id := range viewers {
				if id != state.LastControllerID {
					candidates = append(candidates, id)
				}
			}
			if len(candidates) == 1 {
				return candidates[0], nil
			}
		}
		return "", fmt.Errorf("multiple viewer clients attached; use --client-id")
	}
}

func resolveReleaseTarget(state protocol.Status, explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if state.ControllerClientID == "" {
		return "", nil
	}
	return state.ControllerClientID, nil
}

func resolveDetachTarget(state protocol.Status, explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}

	viewers := make([]string, 0, len(state.Clients))
	for _, client := range state.Clients {
		if client.Role == protocol.RoleViewer {
			viewers = append(viewers, client.ID)
		}
	}

	if len(viewers) == 1 {
		return viewers[0], nil
	}
	if len(viewers) > 1 {
		return "", fmt.Errorf("multiple viewer clients attached; use --client-id")
	}
	if len(state.Clients) == 1 {
		return state.Clients[0].ID, nil
	}
	return "", fmt.Errorf("no detachable viewer client inferred; use --client-id")
}

func expandSessionPattern(pattern string) ([]string, error) {
	baseDir, err := session.DefaultBaseDir()
	if err != nil {
		return nil, err
	}
	names, err := session.ListSessionNames(baseDir)
	if err != nil {
		return nil, err
	}
	if !strings.ContainsAny(pattern, "*?[") {
		return []string{pattern}, nil
	}

	matches := make([]string, 0, len(names))
	for _, name := range names {
		ok, err := filepath.Match(pattern, name)
		if err != nil {
			return nil, err
		}
		if ok {
			matches = append(matches, name)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("no sessions match %q", pattern)
	}
	return matches, nil
}

func startupSize(fallbackRows, fallbackCols int) (int, int) {
	size, err := session.CurrentTerminalSize()
	if err == nil && size.Rows > 0 && size.Cols > 0 {
		return size.Rows, size.Cols
	}
	return fallbackRows, fallbackCols
}

// childCommand drops an optional leading "--" separator. start and new stop
// flag parsing at the session name, so the separator reaches args verbatim and
// would otherwise be started as the program name.
func childCommand(args []string) []string {
	if len(args) > 0 && args[0] == "--" {
		return args[1:]
	}
	return args
}
