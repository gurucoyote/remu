package session

import (
	"fmt"
	"net"
	"time"

	"github.com/esar/tools/go/ptyshare/internal/protocol"
)

func SendAcquire(paths Paths, sessionName, clientID string, force bool) error {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	if err := SendJSON(conn, protocol.AcquireRequest{
		Type:     protocol.MessageAcquire,
		Session:  sessionName,
		ClientID: clientID,
		Force:    force,
	}); err != nil {
		return err
	}
	return readSingleResponse(conn)
}

func SendRelease(paths Paths, sessionName, clientID string) error {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	if err := SendJSON(conn, protocol.ReleaseRequest{
		Type:     protocol.MessageRelease,
		Session:  sessionName,
		ClientID: clientID,
	}); err != nil {
		return err
	}
	return readSingleResponse(conn)
}

func SendDetach(paths Paths, sessionName, clientID string) error {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	if err := SendJSON(conn, protocol.DetachRequest{
		Type:     protocol.MessageDetachReq,
		Session:  sessionName,
		ClientID: clientID,
	}); err != nil {
		return err
	}
	return readSingleResponse(conn)
}

func readSingleResponse(conn net.Conn) error {
	var probe struct {
		Type protocol.MessageType `json:"type"`
	}
	resp, err := ReadJSON[struct {
		Type    protocol.MessageType `json:"type"`
		Message string               `json:"message,omitempty"`
	}](conn)
	if err != nil {
		return err
	}
	probe.Type = resp.Type
	if probe.Type == protocol.MessageError {
		return fmt.Errorf("%s", resp.Message)
	}
	return nil
}
