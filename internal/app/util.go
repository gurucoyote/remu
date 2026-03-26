package app

import (
	"fmt"
	"os"
	"time"

	"github.com/esar/tools/go/ptyshare/internal/protocol"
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
