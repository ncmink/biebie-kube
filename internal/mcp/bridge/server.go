package bridge

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
)

const (
	maxMessageBytes = 1 << 20
	readTimeout     = 5 * time.Second
	writeTimeout    = 5 * time.Second
)

// Handler serves one authenticated tool call inside the desktop.
//
// The bridge takes an interface rather than the dispatcher itself because the
// helper links this package, and the dispatcher links the Kubernetes client.
type Handler interface {
	Serve(ctx context.Context, token []byte, tool domain.McpTool, params json.RawMessage) contract.Response
}

// Server accepts helper connections and forwards to the MCP service.
type Server struct {
	svc      Handler
	endpoint Endpoint

	mu       sync.Mutex
	listener net.Listener
	closed   chan struct{}
}

// NewServer prepares a bridge for the desktop MCP service.
func NewServer(svc Handler) (*Server, error) {
	ep, err := DefaultEndpoint()
	if err != nil {
		return nil, err
	}
	return &Server{svc: svc, endpoint: ep, closed: make(chan struct{})}, nil
}

// Start binds the endpoint and records its address for helpers.
func (s *Server) Start() error {
	ln, err := platformListen(s.endpoint)
	if err != nil {
		return fmt.Errorf("listen MCP bridge: %w", err)
	}
	if err := WriteAddressFile(s.endpoint.Address); err != nil {
		_ = ln.Close()
		return err
	}
	s.mu.Lock()
	s.listener = ln
	s.mu.Unlock()

	go s.acceptLoop(ln)
	return nil
}

// Close shuts down the bridge.
func (s *Server) Close() error {
	select {
	case <-s.closed:
	default:
		close(s.closed)
	}
	s.mu.Lock()
	ln := s.listener
	s.listener = nil
	s.mu.Unlock()
	if ln != nil {
		return ln.Close()
	}
	return nil
}

func (s *Server) acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-s.closed:
				return
			default:
				continue
			}
		}
		if !peerAuthorized(conn) {
			_ = conn.Close()
			continue
		}
		go s.serve(conn)
	}
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
	reader := bufio.NewReader(io.LimitReader(conn, maxMessageBytes+1))
	payload, err := reader.ReadBytes('\n')
	if err != nil {
		return
	}

	var wire wireRequest
	if err := json.Unmarshal(payload, &wire); err != nil {
		s.write(conn, contract.Response{Error: "invalid json", Code: contract.ErrInvalidInput})
		return
	}
	token, err := base64.StdEncoding.DecodeString(wire.Token)
	if err != nil {
		s.write(conn, contract.Response{Error: "invalid token", Code: contract.ErrUnauthorized})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	s.write(conn, s.svc.Serve(ctx, token, domain.McpTool(wire.Tool), wire.Params))
}

type wireRequest struct {
	Token  string          `json:"token"`
	Tool   string          `json:"tool"`
	Params json.RawMessage `json:"params"`
}

func (s *Server) write(conn net.Conn, resp contract.Response) {
	_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	body, err := json.Marshal(resp)
	if err != nil {
		return
	}
	body = append(body, '\n')
	_, _ = io.WriteString(conn, string(body))
}
