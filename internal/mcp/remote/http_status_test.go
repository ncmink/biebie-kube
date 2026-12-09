package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/httptransport"
)

// storeGateway authorizes against a real Store so revocation and expiry are
// the store's own decisions, not a fake's.
type storeGateway struct{ store *Store }

func (g storeGateway) AuthorizeHTTPBearer(token string) (string, int64, []byte, error) {
	secret, err := httptransport.DecodeBearerSecret(token)
	if err != nil {
		return "", 0, nil, err
	}
	pubID, _, err := g.store.Authorize(secret)
	if err != nil {
		return "", 0, nil, err
	}
	return pubID, time.Now().Add(time.Hour).Unix(), secret, nil
}

func (storeGateway) DispatchRemote(context.Context, []byte, domain.McpTool, json.RawMessage) contract.Response {
	return contract.Response{OK: true, Data: json.RawMessage(`{}`)}
}

const initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"n2","version":"0"}}}`

func TestHTTPBearerStatusesAndNoStore(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mint := func(grantID string) domain.McpRemotePublicationCreated {
		created, err := store.Create(grantID, time.Now().UTC().Add(time.Hour), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	valid := mint("mcp_valid")
	revoked := mint("mcp_revoked")
	if !store.Revoke(revoked.Publication.ID) {
		t.Fatal("revoke failed")
	}
	expired := mint("mcp_expired")
	store.mu.Lock()
	store.byID[expired.Publication.ID].ExpiresAt = time.Now().UTC().Add(-time.Second)
	store.mu.Unlock()
	unknown := domain.McpRemoteBearerPrefix + base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))

	cfg := httptransport.Config{Host: "127.0.0.1", Port: 17890}
	handler := httptransport.NewServer(storeGateway{store}, cfg).Handler()
	for _, tc := range []struct {
		name   string
		header string
		status int
	}{
		{"missing", "", http.StatusUnauthorized},
		{"malformed", "Bearer not-a-biebie-token", http.StatusUnauthorized},
		{"unknown", "Bearer " + unknown, http.StatusUnauthorized},
		{"expired", "Bearer " + expired.Bearer, http.StatusUnauthorized},
		{"revoked", "Bearer " + revoked.Bearer, http.StatusUnauthorized},
		{"valid", "Bearer " + valid.Bearer, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, httptransport.MountPath, strings.NewReader(initializeBody))
			req.Host = "127.0.0.1:17890"
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			body, _ := io.ReadAll(rec.Body)
			if rec.Code != tc.status {
				t.Fatalf("status %d want %d body %s", rec.Code, tc.status, body)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control %q", got)
			}
			if tc.header != "" && strings.Contains(string(body), strings.TrimPrefix(tc.header, "Bearer ")) {
				t.Fatal("response echoed the presented bearer")
			}
		})
	}
}
