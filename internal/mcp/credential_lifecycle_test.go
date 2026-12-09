package mcp

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/remote"
)

func decodeRemoteSecret(t *testing.T, bearer string) []byte {
	t.Helper()
	if !strings.HasPrefix(bearer, domain.McpRemoteBearerPrefix) {
		t.Fatalf("bearer %q missing prefix", bearer)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(bearer, domain.McpRemoteBearerPrefix))
	if err != nil {
		t.Fatalf("decode remote bearer: %v", err)
	}
	return raw
}

func TestRemoteOnlyGrantLifecycleAndNoTransportEscalation(t *testing.T) {
	dir := t.TempDir()
	grants, err := grant.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer grants.Close()

	remoteStore, err := remote.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(nil, nil, nil, nil, nil, nil, nil, grants, remoteStore)
	svc.SetEnabled(true)

	// 1. Create remote-only grant
	view, tok, err := grants.Create(domain.McpGrantInput{
		ClientLabel:    "Grok",
		ClientPreset:   domain.McpClientGrok,
		ClusterID:      "cls-1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		CredentialMode: domain.McpCredentialModeRemote,
		DataSharingAck: true,
	}, "epoch-1")
	if err != nil {
		t.Fatal(err)
	}
	if view.HasLocalCredential || tok != nil {
		t.Fatalf("remote-only grant issued local credential: view=%+v tok=%v", view, tok)
	}
	if _, err := os.Stat(filepath.Join(dir, view.ID+".token")); !os.IsNotExist(err) {
		t.Fatalf("unexpected .token file for remote-only grant: %v", err)
	}

	// 2. ClientConfig must refuse to expose local client configuration for a remote-only grant
	if _, err := svc.ClientConfig(view.ID, "/usr/local/bin/biebie-kube-mcp"); err == nil {
		t.Fatal("ClientConfig succeeded for remote-only grant; expected refusal")
	}

	// 3. Mint remote HTTP bearer
	pubCreated, err := svc.EnableRemotePublication(domain.McpRemotePublicationInput{
		GrantID:     view.ID,
		LifetimeMin: 60,
	})
	if err != nil {
		t.Fatalf("EnableRemotePublication: %v", err)
	}
	pubID, _, secret, err := svc.AuthorizeHTTPBearer(pubCreated.Bearer)
	if err != nil {
		t.Fatalf("AuthorizeHTTPBearer valid bearer: %v", err)
	}
	if pubID != pubCreated.Publication.ID {
		t.Fatalf("pubID = %q, want %q", pubID, pubCreated.Publication.ID)
	}

	// 4. Remote-only grant is rejected on local bridge (both empty/random bytes AND remote bearer)
	if resp := svc.Serve(context.Background(), nil, domain.McpToolListSharedClusters, nil); resp.OK {
		t.Fatal("empty token accepted on local bridge")
	}
	if resp := svc.Serve(context.Background(), make([]byte, 32), domain.McpToolListSharedClusters, nil); resp.OK {
		t.Fatal("zero token accepted on local bridge")
	}
	if resp := svc.Serve(context.Background(), secret, domain.McpToolListSharedClusters, nil); resp.OK || resp.Code != contract.ErrUnauthorized {
		t.Fatalf("remote bearer accepted on local bridge: %+v", resp)
	}

	// 5. Policy gate: disabling "Allow new grants" (`SetEnabled(false)`) must block alternate transport escalation (`IssueLocalCredential` and `EnableRemotePublication`)
	svc.SetEnabled(false)
	if _, err := svc.IssueLocalCredential(view.ID); err == nil {
		t.Fatal("IssueLocalCredential succeeded while MCP new grants were disabled")
	}
	if _, err := os.Stat(filepath.Join(dir, view.ID+".token")); !os.IsNotExist(err) {
		t.Fatal("failed IssueLocalCredential wrote .token file")
	}

	// Existing remote bearer continues working until revoked/expired (per-credential isolation)
	if _, _, _, err := svc.AuthorizeHTTPBearer(pubCreated.Bearer); err != nil {
		t.Fatalf("existing remote bearer should remain valid while new grants are paused: %v", err)
	}

	// 6. Re-enable new grants and explicitly opt in to dual access
	svc.SetEnabled(true)
	dualView, err := svc.IssueLocalCredential(view.ID)
	if err != nil {
		t.Fatalf("explicit IssueLocalCredential: %v", err)
	}
	if !dualView.HasLocalCredential {
		t.Fatal("expected HasLocalCredential=true after explicit IssueLocalCredential")
	}
	cfg, err := svc.ClientConfig(view.ID, "/usr/local/bin/biebie-kube-mcp")
	if err != nil || cfg.GrantID != view.ID {
		t.Fatalf("ClientConfig after explicit local credential issue failed: %v", err)
	}

	// Read local token from disk and verify it is accepted on local bridge Auth, yet rejected on HTTP!
	rawTokenFile, err := os.ReadFile(filepath.Join(dir, view.ID+".token"))
	if err != nil {
		t.Fatal(err)
	}
	localTok, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(rawTokenFile)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := grants.Authorize(localTok); err != nil {
		t.Fatalf("local token Authorize failed: %v", err)
	}
	if _, _, _, err := svc.AuthorizeHTTPBearer(strings.TrimSpace(string(rawTokenFile))); err == nil {
		t.Fatal("local token accepted on HTTP")
	}
	if _, _, _, err := svc.AuthorizeHTTPBearer(domain.McpRemoteBearerPrefix + base64.RawURLEncoding.EncodeToString(localTok)); err == nil {
		t.Fatal("rmcp_-prefixed local token bytes accepted on HTTP")
	}

	// 7. Revoking ONLY local credential leaves remote bearer active!
	if !svc.RevokeLocalCredential(view.ID) {
		t.Fatal("RevokeLocalCredential failed")
	}
	if _, err := grants.Authorize(localTok); err == nil {
		t.Fatal("revoked local credential still accepted")
	}
	if _, err := svc.ClientConfig(view.ID, "/usr/local/bin/biebie-kube-mcp"); err == nil {
		t.Fatal("ClientConfig succeeded after RevokeLocalCredential")
	}
	if _, _, _, err := svc.AuthorizeHTTPBearer(pubCreated.Bearer); err != nil {
		t.Fatalf("remote bearer invalidated by local-only credential revocation: %v", err)
	}
}

func TestFailedRemotePublicationAndRollbackIsolation(t *testing.T) {
	dir := t.TempDir()
	grants, err := grant.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer grants.Close()

	remoteStore, err := remote.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(nil, nil, nil, nil, nil, nil, nil, grants, remoteStore)
	svc.SetEnabled(true)

	// Unrelated existing local grant + unrelated remote grant must stay completely untouched
	existingLocal, existingLocalTok, err := grants.Create(domain.McpGrantInput{
		ClientLabel:    "Cursor",
		ClusterID:      "cls-1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		CredentialMode: domain.McpCredentialModeLocal,
		DataSharingAck: true,
	}, "ep-1")
	if err != nil {
		t.Fatal(err)
	}

	// Now create a new remote-only grant, then trigger a failed EnableRemotePublication (exceeding MaxRemoteBearerLifetimeMin)
	newRemoteGrant, _, err := grants.Create(domain.McpGrantInput{
		ClientLabel:    "Grok",
		ClusterID:      "cls-1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		CredentialMode: domain.McpCredentialModeRemote,
		DataSharingAck: true,
	}, "ep-1")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.EnableRemotePublication(domain.McpRemotePublicationInput{
		GrantID:     newRemoteGrant.ID,
		LifetimeMin: domain.MaxRemoteBearerLifetimeMin + 60, // invalid → fails
	}); err == nil {
		t.Fatal("expected EnableRemotePublication with excessive TTL to fail")
	}

	// Roll back ONLY newRemoteGrant
	if !svc.RevokeGrant(newRemoteGrant.ID) {
		t.Fatal("rollback RevokeGrant failed")
	}
	if _, ok := grants.Get(newRemoteGrant.ID); ok {
		t.Fatal("rolled-back grant still present")
	}

	// Existing local grant and its .token file remain 100% intact
	if _, err := grants.Authorize(existingLocalTok); err != nil {
		t.Fatalf("unrelated local grant broken by rollback: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, existingLocal.ID+".token")); err != nil {
		t.Fatalf("unrelated local .token file missing: %v", err)
	}
}

func TestRotationDuringConcurrentRequestsAndDesktopRestartOrphanCleanup(t *testing.T) {
	dir := t.TempDir()
	grants1, err := grant.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	remote1, err := remote.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc1 := NewService(nil, nil, nil, nil, nil, nil, nil, grants1, remote1)
	svc1.SetEnabled(true)

	view, _, err := grants1.Create(domain.McpGrantInput{
		ClientLabel:    "Grok",
		ClusterID:      "cls-1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		CredentialMode: domain.McpCredentialModeRemote,
		DataSharingAck: true,
	}, "ep-1")
	if err != nil {
		t.Fatal(err)
	}
	pub, err := svc1.EnableRemotePublication(domain.McpRemotePublicationInput{
		GrantID:     view.ID,
		LifetimeMin: 60,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Concurrent AuthorizeHTTPBearer calls racing against RotateRemotePublication
	var wg sync.WaitGroup
	currentBearer := pub.Bearer
	var bearerMu sync.RWMutex

	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 40 {
				bearerMu.RLock()
				b := currentBearer
				bearerMu.RUnlock()
				_, _, _, _ = svc1.AuthorizeHTTPBearer(b)
			}
		}()
	}

	var rotated domain.McpRemotePublicationCreated
	for range 10 {
		r, err := svc1.RotateRemotePublication(pub.Publication.ID)
		if err != nil {
			t.Fatalf("RotateRemotePublication failed under load: %v", err)
		}
		rotated = r
		bearerMu.Lock()
		currentBearer = r.Bearer
		bearerMu.Unlock()
	}
	wg.Wait()

	// Old bearer rejected; latest rotated bearer accepted
	if _, _, _, err := svc1.AuthorizeHTTPBearer(pub.Bearer); err == nil {
		t.Fatal("pre-rotation bearer still accepted")
	}
	if _, _, _, err := svc1.AuthorizeHTTPBearer(rotated.Bearer); err != nil {
		t.Fatalf("latest rotated bearer rejected: %v", err)
	}

	// Simulate abrupt desktop restart: release grants1 lock WITHOUT calling ShutdownGrants(),
	// so `rmcp_<id>.meta` remains on disk while in-memory grants disappear.
	grants1.Close()

	grants2, err := grant.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer grants2.Close()
	remote2, err := remote.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc2 := NewService(nil, nil, nil, nil, nil, nil, nil, grants2, remote2)
	svc2.SetEnabled(true)

	// Orphaned publication is visible in ListRemotePublications until revoked or first auth attempt
	if len(svc2.ListRemotePublications()) != 1 {
		t.Fatalf("expected 1 orphaned remote publication loaded from disk, got %d", len(svc2.ListRemotePublications()))
	}

	// Rotating an orphaned publication must fail cleanly and clean up its .meta
	if _, err := svc2.RotateRemotePublication(pub.Publication.ID); err == nil {
		t.Fatal("expected RotateRemotePublication on orphaned grant to fail")
	}
	if len(svc2.ListRemotePublications()) != 0 {
		t.Fatal("expected orphaned publication to be cleaned up on failed rotate/authorize")
	}
	if _, _, _, err := svc2.AuthorizeHTTPBearer(rotated.Bearer); err == nil {
		t.Fatal("orphaned remote bearer accepted after desktop restart")
	}
}
