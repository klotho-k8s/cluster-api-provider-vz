/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package control is the tiny Unix-domain-socket line protocol between
// capvz-daemon (client) and each capvz-runner (server). The daemon holds no VM
// objects; it asks the runner for live status and tells it to stop over this
// channel. One JSON request and one JSON response per connection, newline
// framed. It is deliberately minimal so it compiles and is testable on any
// platform (AF_UNIX is available on macOS, Linux and modern Windows).
package control

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

// Op identifies a control operation.
type Op string

const (
	// OpStatus asks the runner for its VM's current state and addresses.
	OpStatus Op = "status"
	// OpStop asks the runner to stop its VM. Force requests an immediate
	// (ungraceful) stop; otherwise a guest shutdown is requested.
	OpStop Op = "stop"
)

// Request is a single control request from the daemon to a runner.
type Request struct {
	Op    Op   `json:"op"`
	Force bool `json:"force,omitempty"`
}

// Response is a single control response from a runner to the daemon.
type Response struct {
	// State is the normalized VM state ("Running", "Stopped", ...).
	State string `json:"state"`
	// IPs are the guest IP addresses the runner has discovered.
	IPs []string `json:"ips,omitempty"`
	// Error is non-empty when the runner could not satisfy the request.
	Error string `json:"error,omitempty"`
}

// Handler is implemented by the runner to answer control requests.
type Handler interface {
	// Status returns the current VM state and discovered addresses.
	Status() (state string, ips []string)
	// Stop requests the VM stop; force skips the graceful guest shutdown.
	Stop(force bool) error
}

// Query dials the runner's socket, issues one request, and returns the response.
func Query(socketPath string, req Request, timeout time.Duration) (*Response, error) {
	d := net.Dialer{Timeout: timeout}
	conn, err := d.Dial("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("control: dial %s: %w", socketPath, err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	enc := json.NewEncoder(conn)
	if err := enc.Encode(req); err != nil {
		return nil, fmt.Errorf("control: write request: %w", err)
	}
	var resp Response
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&resp); err != nil {
		return nil, fmt.Errorf("control: read response: %w", err)
	}
	return &resp, nil
}

// Serve listens on socketPath and dispatches requests to h until ctx is
// cancelled. It removes any stale socket file first and cleans up on exit. It is
// the runner side of the protocol.
func Serve(ctx context.Context, socketPath string, h Handler) error {
	_ = os.Remove(socketPath)
	lis, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("control: listen %s: %w", socketPath, err)
	}
	go func() {
		<-ctx.Done()
		_ = lis.Close()
		_ = os.Remove(socketPath)
	}()
	for {
		conn, err := lis.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("control: accept: %w", err)
		}
		go handleConn(conn, h)
	}
}

func handleConn(conn net.Conn, h Handler) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	var req Request
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		_ = json.NewEncoder(conn).Encode(Response{Error: "bad request: " + err.Error()})
		return
	}

	var resp Response
	switch req.Op {
	case OpStatus:
		state, ips := h.Status()
		resp = Response{State: state, IPs: ips}
	case OpStop:
		if err := h.Stop(req.Force); err != nil {
			resp = Response{Error: err.Error()}
		} else {
			state, ips := h.Status()
			resp = Response{State: state, IPs: ips}
		}
	default:
		resp = Response{Error: fmt.Sprintf("unknown op %q", req.Op)}
	}
	_ = json.NewEncoder(conn).Encode(resp)
}
