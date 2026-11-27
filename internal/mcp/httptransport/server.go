package httptransport

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"biebie-kube/internal/domain"
)

// Server is the loopback Streamable HTTP MCP listener.
type Server struct {
	gateway Gateway
	cfg     Config

	mu      sync.Mutex
	http    *http.Server
	ln      net.Listener
	state   domain.McpRemoteTransportState
	problem string
}

// NewServer prepares a listener (not started).
func NewServer(gateway Gateway, cfg Config) *Server {
	cfg.ApplyDefaults()
	return &Server{
		gateway: gateway,
		cfg:     cfg,
		state:   domain.McpRemoteStopped,
	}
}

// State reports listener status.
func (s *Server) State() (domain.McpRemoteTransportState, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, s.problem
}

// Config returns the active configuration.
func (s *Server) Config() Config { return s.cfg }

// SetConfig updates host/port validation rules without restarting.
func (s *Server) SetConfig(cfg Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg.ApplyDefaults()
	s.cfg = cfg
}

// Start binds loopback and serves /mcp.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		return nil
	}
	addr := s.cfg.ListenAddress()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		s.state = domain.McpRemoteFailed
		s.problem = "port unavailable"
		return err
	}
	handler := s.buildHandler()
	s.http = &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16,
		BaseContext: func(net.Listener) context.Context {
			return context.Background()
		},
	}
	s.ln = ln
	s.state = domain.McpRemoteListening
	s.problem = ""
	go func() {
		_ = s.http.Serve(ln)
	}()
	return nil
}

// Stop shuts down the listener gracefully.
func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.http == nil {
		s.state = domain.McpRemoteStopped
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.http.Shutdown(ctx)
	if s.ln != nil {
		_ = s.ln.Close()
	}
	s.http = nil
	s.ln = nil
	s.state = domain.McpRemoteStopped
	s.problem = ""
}

func (s *Server) buildHandler() http.Handler {
	stream := sdkmcp.NewStreamableHTTPHandler(
		s.newSDKServer,
		&sdkmcp.StreamableHTTPOptions{Stateless: true},
	)
	verifier := func(_ context.Context, token string, _ *http.Request) (*sdkauth.TokenInfo, error) {
		pubID, exp, _, err := s.gateway.AuthorizeHTTPBearer(token)
		if err != nil {
			return nil, sdkauth.ErrInvalidToken
		}
		return &sdkauth.TokenInfo{
			UserID:     pubID,
			Expiration: time.Unix(exp, 0).UTC(),
		}, nil
	}
	mcpHandler := sdkauth.RequireBearerToken(verifier, nil)(stream)
	mux := http.NewServeMux()
	mux.Handle(MountPath, securityMiddleware(s.cfg, mcpHandler))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		setNoCache(w)
		http.NotFound(w, r)
	})
	return mux
}

func (s *Server) newSDKServer(req *http.Request) *sdkmcp.Server {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    "biebie-kube",
		Version: "0.2.24",
	}, nil)
	auth := req.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return server
	}
	secret, err := DecodeBearerSecret(strings.TrimPrefix(auth, "Bearer "))
	if err != nil {
		return server
	}
	registerTools(server, s.gateway, secret)
	return server
}

func registerTools(server *sdkmcp.Server, gateway Gateway, secret []byte) {
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        string(domain.McpToolListSharedClusters),
		Description: "List clusters and namespaces covered by this grant",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, _ struct{}) (*sdkmcp.CallToolResult, any, error) {
		return callTool(ctx, gateway, secret, domain.McpToolListSharedClusters, nil)
	})

	type listArgs struct {
		ClusterID string `json:"clusterId" jsonschema:"required"`
		Kind      string `json:"kind" jsonschema:"required"`
		Namespace string `json:"namespace" jsonschema:"required"`
		Cursor    string `json:"cursor,omitempty"`
	}
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        string(domain.McpToolListResources),
		Description: "List safe resource summaries for one namespace page",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, args listArgs) (*sdkmcp.CallToolResult, any, error) {
		return callTool(ctx, gateway, secret, domain.McpToolListResources, args)
	})

	type refArgs struct {
		ClusterID   string `json:"clusterId" jsonschema:"required"`
		Kind        string `json:"kind" jsonschema:"required"`
		Namespace   string `json:"namespace" jsonschema:"required"`
		Name        string `json:"name" jsonschema:"required"`
		ExpectedUID string `json:"expectedUid,omitempty"`
	}
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        string(domain.McpToolGetResourceSummary),
		Description: "Fetch one safe resource summary",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, args refArgs) (*sdkmcp.CallToolResult, any, error) {
		return callTool(ctx, gateway, secret, domain.McpToolGetResourceSummary, args)
	})
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        string(domain.McpToolExplainResource),
		Description: "Explain Why for one resource using safe projections",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, args refArgs) (*sdkmcp.CallToolResult, any, error) {
		return callTool(ctx, gateway, secret, domain.McpToolExplainResource, args)
	})
}

func callTool(ctx context.Context, gateway Gateway, secret []byte, tool domain.McpTool, params any) (*sdkmcp.CallToolResult, any, error) {
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return nil, nil, err
		}
		raw = b
	}
	resp := gateway.DispatchRemote(ctx, secret, tool, raw)
	if !resp.OK {
		return &sdkmcp.CallToolResult{
			IsError: true,
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: resp.Error}},
		}, map[string]any{"code": resp.Code}, nil
	}
	var structured any
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &structured); err != nil {
			return nil, nil, err
		}
	}
	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: string(resp.Data)}},
	}, structured, nil
}

// DecodeBearerSecret parses the Authorization bearer string.
func DecodeBearerSecret(token string) ([]byte, error) {
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, domain.McpRemoteBearerPrefix) {
		return nil, errors.New("invalid bearer")
	}
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, domain.McpRemoteBearerPrefix))
	if err != nil {
		return nil, errors.New("invalid bearer")
	}
	if len(secret) != 32 {
		return nil, errors.New("invalid bearer")
	}
	return secret, nil
}

// LocalEndpointURL builds the configured loopback MCP URL.
func LocalEndpointURL(cfg Config) string {
	cfg.ApplyDefaults()
	return fmt.Sprintf("http://%s:%d%s", cfg.Host, cfg.Port, MountPath)
}

// PublicEndpointURL builds https://host/mcp when configured.
func PublicEndpointURL(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	return fmt.Sprintf("https://%s%s", host, MountPath)
}