package httptransport

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"errors"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/tools"
)

type staticGateway struct {
	bearer string
	secret []byte
}

func (g staticGateway) AuthorizeHTTPBearer(token string) (string, int64, []byte, error) {
	if token != g.bearer {
		return "", 0, nil, errors.New("unauthorized")
	}
	return "rmcp_test", time.Now().Add(time.Hour).Unix(), g.secret, nil
}

func (staticGateway) DispatchRemote(context.Context, []byte, domain.McpTool, json.RawMessage) contract.Response {
	body, _ := json.Marshal(map[string]string{"schemaVersion": "1"})
	return contract.Response{OK: true, Data: body}
}

type headerTrip struct {
	base  http.RoundTripper
	token string
	cache string
}

func (h *headerTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+h.token)
	resp, err := h.base.RoundTrip(req)
	if err == nil {
		h.cache = resp.Header.Get("Cache-Control")
	}
	return resp, nil
}

func TestSDKToolsListAndCall(t *testing.T) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	bearer := domain.McpRemoteBearerPrefix + base64.RawURLEncoding.EncodeToString(raw)
	srv := NewServer(staticGateway{bearer: bearer, secret: raw}, Config{Host: "127.0.0.1", Port: 17890})
	httpSrv := httptest.NewServer(srv.buildHandler())
	defer httpSrv.Close()

	trip := &headerTrip{base: http.DefaultTransport, token: bearer}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test", Version: "0"}, nil)
	session, err := client.Connect(context.Background(), &sdkmcp.StreamableClientTransport{
		Endpoint:   httpSrv.URL + MountPath,
		HTTPClient: &http.Client{Transport: trip},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if trip.cache != "no-store" {
		t.Fatalf("cache-control %q", trip.cache)
	}
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var saw bool
	for _, tool := range listed.Tools {
		if tool.Name == string(domain.McpToolListSharedClusters) {
			saw = true
		}
	}
	if !saw {
		t.Fatalf("tools %+v", listed.Tools)
	}
	got, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{
		Name:      string(domain.McpToolListSharedClusters),
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.IsError {
		t.Fatalf("tool error %+v", got)
	}

	names := map[string]bool{}
	for _, tool := range listed.Tools {
		names[tool.Name] = true
	}
	for _, want := range tools.Names {
		if !names[string(want)] {
			t.Fatalf("HTTP transport missing tool %s: %+v", want, names)
		}
	}
	if len(names) != len(tools.Names) {
		t.Fatalf("HTTP transport tools = %v, want exactly %v", names, tools.Names)
	}
	caps, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{
		Name:      string(domain.McpToolGetGrantCapabilities),
		Arguments: map[string]any{},
	})
	if err != nil || caps.IsError {
		t.Fatalf("get_grant_capabilities over HTTP: %v %+v", err, caps)
	}
}

func TestSSEResponseNoStore(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: {}\n\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	})
	h := securityMiddleware(Config{Host: "127.0.0.1", Port: 17890}, inner)
	req := httptest.NewRequest(http.MethodGet, MountPath, nil)
	req.Host = "127.0.0.1:17890"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache %q", rec.Header().Get("Cache-Control"))
	}
	if !strings.Contains(rec.Body.String(), "data:") {
		t.Fatalf("body %s", rec.Body.String())
	}
}