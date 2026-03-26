package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/esar/tools/go/ptyshare/internal/protocol"
)

func DialControl(socketPath string) (net.Conn, error) {
	return net.Dial("unix", socketPath)
}

func SendJSON(conn net.Conn, msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}
	data = append(data, '\n')
	_, err = conn.Write(data)
	return err
}

func ReadJSON[T any](conn net.Conn) (T, error) {
	var out T
	reader := bufio.NewReader(conn)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(line, &out); err != nil {
		return out, err
	}
	return out, nil
}

func QueryStatus(paths Paths, sessionName string) (protocol.Status, error) {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return protocol.Status{}, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return protocol.Status{}, err
	}
	if err := SendJSON(conn, protocol.StatusRequest{
		Type:    protocol.MessageStatusReq,
		Session: sessionName,
	}); err != nil {
		return protocol.Status{}, err
	}
	resp, err := ReadJSON[protocol.StatusResponse](conn)
	if err != nil {
		return protocol.Status{}, err
	}
	if !resp.OK {
		return protocol.Status{}, fmt.Errorf("%s", resp.Message)
	}
	return resp.State, nil
}

func QueryScreen(paths Paths, sessionName string) (protocol.ScreenSnapshot, error) {
	conn, err := DialControl(paths.SocketPath)
	if err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	if err := SendJSON(conn, protocol.ScreenRequest{
		Type:    protocol.MessageScreenReq,
		Session: sessionName,
	}); err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	resp, err := ReadJSON[protocol.ScreenResponse](conn)
	if err != nil {
		return protocol.ScreenSnapshot{}, err
	}
	if !resp.OK {
		return protocol.ScreenSnapshot{}, fmt.Errorf("%s", resp.Message)
	}
	return resp.Snapshot, nil
}

func WaitForControlSocket(socketPath string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(socketPath); err == nil {
			conn, dialErr := DialControl(socketPath)
			if dialErr == nil {
				_ = conn.Close()
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for control socket %s", socketPath)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
