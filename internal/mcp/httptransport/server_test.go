package httptransport

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
)

type fakeGateway struct {
	ok bool
}

func (f fakeGateway) AuthorizeHTTPBearer(token string) (string, int64, []byte, error) {
	if !f.ok {
		return "", 0, nil, errors.New("unauthorized")
	}
	secret, err := DecodeBearerSecret(token)
	if err != nil {
		return "", 0, nil, err
	}
	return "rmcp_test", time.Now().Add(time.Hour).Unix(), secret, nil
}

func (fakeGateway) DispatchRemote(context.Context, []byte, domain.McpTool, json.RawMessage) contract.Response {
	return contract.Response{OK: true, Data: json.RawMessage(`{"ok":true}`)}
}

func TestHTTPUnauthenticatedRejected(t *testing.T) {
	srv := NewServer(fakeGateway{ok: false}, Config{Host: "127.0.0.1", Port: 17890})
	handler := srv.buildHandler()
	req := httptest.NewRequest(http.MethodPost, MountPath, nil)
	req.Host = "127.0.0.1:17890"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden && rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPInvalidHostRejected(t *testing.T) {
	srv := NewServer(fakeGateway{ok: true}, Config{Host: "127.0.0.1", Port: 17890})
	handler := srv.buildHandler()
	req := httptest.NewRequest(http.MethodGet, MountPath, nil)
	req.Host = "evil.example:17890"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestHTTPCacheControl(t *testing.T) {
	srv := NewServer(fakeGateway{ok: false}, Config{})
	handler := srv.buildHandler()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "127.0.0.1:17890"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache header %q", rec.Header().Get("Cache-Control"))
	}
	_, _ = io.ReadAll(rec.Body)
}