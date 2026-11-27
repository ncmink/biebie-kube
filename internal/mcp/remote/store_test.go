package remote

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"biebie-kube/internal/domain"
)

func decodeBearer(t *testing.T, bearer string) []byte {
	t.Helper()
	if !strings.HasPrefix(bearer, domain.McpRemoteBearerPrefix) {
		t.Fatalf("bearer %q missing %s prefix", bearer, domain.McpRemoteBearerPrefix)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(bearer, domain.McpRemoteBearerPrefix))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestRemoteCreateAuthorizeRotateRevoke(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	grantExpires := time.Now().UTC().Add(2 * time.Hour)
	created, err := store.Create("mcp_abc", grantExpires, 0)
	if err != nil {
		t.Fatal(err)
	}
	secret := decodeBearer(t, created.Bearer)
	pubID, grantID, err := store.Authorize(secret)
	if err != nil || pubID != created.Publication.ID || grantID != "mcp_abc" {
		t.Fatalf("authorize: id=%q grant=%q err=%v", pubID, grantID, err)
	}

	_, err = store.Create("mcp_abc", grantExpires, 0)
	if err == nil {
		t.Fatal("expected duplicate grant publication error")
	}

	rotated, err := store.Rotate(created.Publication.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Authorize(secret); err == nil {
		t.Fatal("old bearer should fail after rotate")
	}
	newSecret := decodeBearer(t, rotated.Bearer)
	if _, _, err := store.Authorize(newSecret); err != nil {
		t.Fatalf("new bearer: %v", err)
	}

	if !store.Revoke(created.Publication.ID) {
		t.Fatal("revoke failed")
	}
	if _, _, err := store.Authorize(newSecret); err == nil {
		t.Fatal("revoked bearer should fail")
	}
}

func TestRemoteCascadeForGrant(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewStore(dir)
	exp := time.Now().UTC().Add(time.Hour)
	c1, _ := store.Create("mcp_1", exp, 0)
	c2, _ := store.Create("mcp_2", exp, 0)
	if n := store.RevokeForGrant("mcp_1"); n != 1 {
		t.Fatalf("revoke for grant: %d", n)
	}
	sec := decodeBearer(t, c1.Bearer)
	if _, _, err := store.Authorize(sec); err == nil {
		t.Fatal("cascade should remove publication")
	}
	sec2 := decodeBearer(t, c2.Bearer)
	if _, _, err := store.Authorize(sec2); err != nil {
		t.Fatal("other grant should remain")
	}
}

func TestRemoteTTLCappedByGrant(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewStore(dir)
	grantExp := time.Now().UTC().Add(30 * time.Minute)
	created, err := store.Create("mcp_x", grantExp, 0)
	if err != nil {
		t.Fatal(err)
	}
	if created.Publication.ExpiresAt.After(grantExp.Add(time.Second)) {
		t.Fatalf("expires %v after grant %v", created.Publication.ExpiresAt, grantExp)
	}
}

func TestRemoteReloadMeta(t *testing.T) {
	dir := t.TempDir()
	s1, _ := NewStore(dir)
	exp := time.Now().UTC().Add(time.Hour)
	created, _ := s1.Create("mcp_r", exp, 0)
	secret := decodeBearer(t, created.Bearer)

	s2, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s2.Authorize(secret); err != nil {
		t.Fatal(err)
	}
	list := s2.List()
	if len(list) != 1 || list[0].ID != created.Publication.ID {
		t.Fatalf("list %+v", list)
	}
	_ = domain.McpRemotePublication{}
}

func TestRemoteHashAtRestOmitsPlaintext(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	created, err := store.Create("mcp_h", time.Now().UTC().Add(time.Hour), 0)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var metaPath string
	for _, ent := range entries {
		if strings.HasSuffix(ent.Name(), ".meta") {
			metaPath = filepath.Join(dir, ent.Name())
		}
	}
	data, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), created.Bearer) {
		t.Fatal("plaintext bearer stored in meta")
	}
	var meta map[string]any
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatal(err)
	}
	if meta["secretHash"] == "" || meta["bearer"] != nil {
		t.Fatalf("meta %+v", meta)
	}
}

func TestRemoteExpiredAndUnknownRejected(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewStore(dir)
	created, err := store.Create("mcp_e", time.Now().UTC().Add(time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	secret := decodeBearer(t, created.Bearer)
	store.mu.Lock()
	store.byID[created.Publication.ID].ExpiresAt = time.Now().UTC().Add(-time.Second)
	store.mu.Unlock()
	if _, _, err := store.Authorize(secret); err == nil {
		t.Fatal("expired bearer accepted")
	}
	if _, _, err := store.Authorize([]byte("not-a-real-secret-32-bytes!!!!")); err == nil {
		t.Fatal("unknown bearer accepted")
	}
}