package grant

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"biebie-kube/internal/domain"
)

func baseGrantInput() domain.McpGrantInput {
	return domain.McpGrantInput{
		ClientLabel:    "test-agent",
		ClusterID:      "cluster-1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
		LifetimeMin:    15,
	}
}

func TestCredentialIssuanceModesAndCompatibility(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// 1. Legacy caller (neither CredentialMode nor IssueLocalToken set) → Local credential issued
	legacyView, legacyTok, err := s.Create(baseGrantInput(), "ep-1")
	if err != nil {
		t.Fatalf("legacy create: %v", err)
	}
	if !legacyView.HasLocalCredential {
		t.Fatal("legacy grant must default to HasLocalCredential=true")
	}
	if len(legacyTok) != 32 {
		t.Fatalf("legacy token len = %d, want 32", len(legacyTok))
	}
	if _, err := os.Stat(filepath.Join(dir, legacyView.ID+".token")); err != nil {
		t.Fatalf("expected legacy .token file: %v", err)
	}
	if _, err := s.Authorize(legacyTok); err != nil {
		t.Fatalf("legacy authorize: %v", err)
	}

	// 2. Remote-only via CredentialMode="remote" → No local secret, no .token file, rejected on bridge
	remIn := baseGrantInput()
	remIn.ClientLabel = "grok-remote"
	remIn.CredentialMode = domain.McpCredentialModeRemote
	remView, remTok, err := s.Create(remIn, "ep-1")
	if err != nil {
		t.Fatalf("remote-only create: %v", err)
	}
	if remView.HasLocalCredential {
		t.Fatal("remote-only grant must have HasLocalCredential=false")
	}
	if remTok != nil {
		t.Fatalf("remote-only token = %v, want nil", remTok)
	}
	if _, err := os.Stat(filepath.Join(dir, remView.ID+".token")); !os.IsNotExist(err) {
		t.Fatalf("remote-only grant must not write .token file, got err=%v", err)
	}
	if _, err := s.Authorize(nil); err == nil {
		t.Fatal("Authorize(nil) must fail")
	}
	if _, err := s.Authorize(make([]byte, 32)); err == nil {
		t.Fatal("Authorize(zero32) must fail")
	}

	// RecordByID must succeed for remote dispatch AND must never expose local token bytes
	rec, ok := s.RecordByID(remView.ID)
	if !ok {
		t.Fatal("RecordByID for remote-only grant failed")
	}
	if len(rec.Token) != 0 {
		t.Fatal("RecordByID leaked token bytes")
	}
	if rec.Cursors == nil {
		t.Fatal("remote-only grant must still initialize pagination Cursors")
	}
	cur := rec.Cursors.Issue(remView.ID, "pods", "default", "k8s-cont-1")
	if got, err := rec.Cursors.Resolve(remView.ID, "pods", "default", cur); err != nil || got != "k8s-cont-1" {
		t.Fatalf("cursor roundtrip on remote-only grant failed: %v, %q", err, got)
	}

	// Even on a local grant, RecordByID must never expose secret bytes
	legacyRec, ok := s.RecordByID(legacyView.ID)
	if !ok {
		t.Fatal("RecordByID legacy failed")
	}
	if len(legacyRec.Token) != 0 {
		t.Fatal("RecordByID on local grant must strip Token bytes")
	}

	// 3. Remote-only via explicit IssueLocalToken=false pointer
	f := false
	ptrIn := baseGrantInput()
	ptrIn.IssueLocalToken = &f
	ptrView, ptrTok, err := s.Create(ptrIn, "ep-1")
	if err != nil {
		t.Fatalf("IssueLocalToken=false create: %v", err)
	}
	if ptrView.HasLocalCredential || ptrTok != nil {
		t.Fatal("IssueLocalToken=false must not mint local token")
	}
	if _, err := os.Stat(filepath.Join(dir, ptrView.ID+".token")); !os.IsNotExist(err) {
		t.Fatal("IssueLocalToken=false must not write .token file")
	}

	// 4. Conflicting CredentialMode and IssueLocalToken must fail explicitly
	conflictIn := baseGrantInput()
	conflictIn.CredentialMode = domain.McpCredentialModeRemote
	tr := true
	conflictIn.IssueLocalToken = &tr
	if _, _, err := s.Create(conflictIn, "ep-1"); err == nil {
		t.Fatal("expected conflicting credentialMode=remote + issueLocalToken=true to fail")
	}

	// 5. Explicit dual issuance: upgrade remView with IssueLocalCredential, then revoke local credential independently
	upgradedView, dualTok, err := s.IssueLocalCredential(remView.ID)
	if err != nil {
		t.Fatalf("IssueLocalCredential: %v", err)
	}
	if !upgradedView.HasLocalCredential || len(dualTok) != 32 {
		t.Fatal("expected HasLocalCredential=true and 32-byte token")
	}
	if _, err := os.Stat(filepath.Join(dir, remView.ID+".token")); err != nil {
		t.Fatalf("expected .token file after explicit issue: %v", err)
	}
	if _, err := s.Authorize(dualTok); err != nil {
		t.Fatalf("Authorize after IssueLocalCredential: %v", err)
	}
	if _, _, err := s.IssueLocalCredential(remView.ID); err == nil {
		t.Fatal("duplicate IssueLocalCredential must be rejected")
	}

	// Revoke ONLY local credential: grant stays alive for remote, .token removed, bridge rejects
	if !s.RevokeLocalCredential(remView.ID) {
		t.Fatal("RevokeLocalCredential returned false")
	}
	if _, err := os.Stat(filepath.Join(dir, remView.ID+".token")); !os.IsNotExist(err) {
		t.Fatal("expected .token removed on RevokeLocalCredential")
	}
	if _, err := s.Authorize(dualTok); err == nil {
		t.Fatal("revoked local token must fail on Authorize")
	}
	stillAlive, ok := s.Get(remView.ID)
	if !ok || stillAlive.HasLocalCredential {
		t.Fatalf("underlying grant must remain alive with HasLocalCredential=false, got ok=%v view=%+v", ok, stillAlive)
	}
}

func TestStaleTokenCleanupSafetyAndInstanceLock(t *testing.T) {
	dir := t.TempDir()

	// Seed dir with:
	// - 2 abandoned valid `mcp_<uuid>.token` files
	// - 1 remote metadata file `rmcp_<uuid>.meta` (must be preserved)
	// - 1 endpoint.txt (must be preserved)
	// - 1 unexpected filename `mcp_not-a-uuid.token` (must be preserved)
	// - 1 unrelated file `notes.txt` (must be preserved)
	// - 1 directory named `mcp_<uuid>.token` (must not be removed)
	abandoned1 := "mcp_" + uuid.NewString() + ".token"
	abandoned2 := "mcp_" + uuid.NewString() + ".token"
	remoteMeta := "rmcp_" + uuid.NewString() + ".meta"
	dirPosingAsToken := "mcp_" + uuid.NewString() + ".token"

	for name, content := range map[string]string{
		abandoned1:            "c2VjcmV0MQ==\n",
		abandoned2:            "c2VjcmV0Mg==\n",
		remoteMeta:            `{"id":"rmcp_test"}`,
		"endpoint.txt":        "/tmp/bridge.sock",
		"mcp_not-a-uuid.token": "keep",
		"notes.txt":           "keep",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, dirPosingAsToken), 0o700); err != nil {
		t.Fatal(err)
	}

	// Symlink posing as `mcp_<uuid>.token` pointing to an outside file (must NOT follow or remove target, and must skip symlink)
	outsideTarget := filepath.Join(t.TempDir(), "precious.txt")
	if err := os.WriteFile(outsideTarget, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkToken := "mcp_" + uuid.NewString() + ".token"
	hasSymlink := true
	if err := os.Symlink(outsideTarget, filepath.Join(dir, symlinkToken)); err != nil {
		if runtime.GOOS == "windows" {
			hasSymlink = false
		} else {
			t.Fatal(err)
		}
	}

	store1, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store1.Close()

	status := store1.CleanupStatus()
	if !status.InstanceOwned {
		t.Fatalf("expected store1 to own instance lock, got %+v", status)
	}
	if status.RemovedCount != 2 {
		t.Fatalf("RemovedCount = %d, want 2", status.RemovedCount)
	}

	// Abandoned regular token files removed
	for _, gone := range []string{abandoned1, abandoned2} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be cleaned up, err=%v", gone, err)
		}
	}

	// Unrelated files, non-UUID token names, remote .meta, and directory preserved
	for _, kept := range []string{remoteMeta, "endpoint.txt", "mcp_not-a-uuid.token", "notes.txt", dirPosingAsToken} {
		if _, err := os.Lstat(filepath.Join(dir, kept)); err != nil {
			t.Fatalf("expected %s to be preserved: %v", kept, err)
		}
	}

	// Symlink target preserved intact and symlink skipped
	if hasSymlink {
		data, err := os.ReadFile(outsideTarget)
		if err != nil || string(data) != "precious" {
			t.Fatalf("outside symlink target altered: err=%v data=%q", err, string(data))
		}
		if _, err := os.Lstat(filepath.Join(dir, symlinkToken)); err != nil {
			t.Fatalf("expected symlink entry itself to be skipped rather than unlinked blindly: %v", err)
		}
	}
}

func TestActiveInstancePreservesCredentialsFromSecondStoreAndIsolatesChannels(t *testing.T) {
	devDir := filepath.Join(t.TempDir(), "biebie-kube-dev", "mcp")
	relDir := filepath.Join(t.TempDir(), "biebie-kube", "mcp")

	// Seed a stale token in relDir to verify devDir startup never touches relDir
	if err := os.MkdirAll(relDir, 0o700); err != nil {
		t.Fatal(err)
	}
	relStale := filepath.Join(relDir, "mcp_"+uuid.NewString()+".token")
	if err := os.WriteFile(relStale, []byte("rel\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Primary active instance opens devDir and creates an active local grant
	primary, err := NewStore(devDir)
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()

	activeView, activeTok, err := primary.Create(baseGrantInput(), "ep-live")
	if err != nil {
		t.Fatal(err)
	}
	activeTokenPath := filepath.Join(devDir, activeView.ID+".token")

	// Release dir was completely untouched by devDir store
	if _, err := os.Stat(relStale); err != nil {
		t.Fatalf("dev store touched release directory: %v", err)
	}

	// A second Store opened against the SAME devDir while `primary` holds `instance.lock`
	// MUST defer destructive cleanup and preserve `activeTokenPath`!
	secondary, err := NewStore(devDir)
	if err != nil {
		t.Fatal(err)
	}
	defer secondary.Close()

	secStatus := secondary.CleanupStatus()
	if secStatus.InstanceOwned {
		t.Fatal("secondary store must NOT claim instance ownership while primary holds lock")
	}
	if secStatus.RemovedCount != 0 {
		t.Fatalf("secondary store removed %d files; must be 0", secStatus.RemovedCount)
	}
	if secStatus.DeferredReason == "" || strings.Contains(secStatus.DeferredReason, string(activeTok)) {
		t.Fatalf("unexpected DeferredReason: %q", secStatus.DeferredReason)
	}

	// Primary's token file on disk and in-memory auth still work
	if _, err := os.Stat(activeTokenPath); err != nil {
		t.Fatalf("primary active token file was deleted by secondary startup! err=%v", err)
	}
	if _, err := primary.Authorize(activeTok); err != nil {
		t.Fatalf("primary Authorize failed: %v", err)
	}

	// Stale/foreign file on disk CANNOT authenticate against secondary's fresh in-memory grant store
	if _, err := secondary.Authorize(activeTok); err == nil {
		t.Fatal("token from another instance authenticated against fresh in-memory store")
	}

	// Now release primary WITHOUT deleting the token file (simulating SIGKILL crash)
	if primary.lock != nil {
		primary.lock.release()
		primary.lock = nil
	}
	secondary.Close()

	// Next launch acquires lock and cleans up the crashed instance's leftover token
	restarted, err := NewStore(devDir)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if !restarted.CleanupStatus().InstanceOwned || restarted.CleanupStatus().RemovedCount != 1 {
		t.Fatalf("restarted cleanup = %+v, want InstanceOwned=true RemovedCount=1", restarted.CleanupStatus())
	}
	if _, err := os.Stat(activeTokenPath); !os.IsNotExist(err) {
		t.Fatalf("expected crashed token to be cleaned after lock release, err=%v", err)
	}
}

func TestSymlinkDirectoryRejectedAndPermissionErrorsHandledSafely(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix symlink & chmod semantics")
	}
	realDir := t.TempDir()
	symlinkDir := filepath.Join(t.TempDir(), "mcp-link")
	if err := os.Symlink(realDir, symlinkDir); err != nil {
		t.Fatal(err)
	}

	// NewStore must refuse a symlinked MCP directory
	if _, err := NewStore(symlinkDir); err == nil {
		t.Fatal("expected symlinked MCP directory to be rejected")
	}

	// sweepAbandonedTokens on an unreadable directory must not panic and must not leak contents
	lockedDir := filepath.Join(t.TempDir(), "unreadable")
	if err := os.Mkdir(lockedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	secretContent := "SUPER_SECRET_TOKEN_MATERIAL"
	tokFile := filepath.Join(lockedDir, "mcp_"+uuid.NewString()+".token")
	if err := os.WriteFile(tokFile, []byte(secretContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockedDir, 0o000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(lockedDir, 0o700) }()

	if os.Geteuid() != 0 {
		rep := sweepAbandonedTokens(lockedDir, nil)
		if strings.Contains(rep.DeferredReason, secretContent) {
			t.Fatal("DeferredReason leaked secret content")
		}
	}
}

func TestGrantExpirationDuringRequests(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	view, tok, err := s.Create(baseGrantInput(), "ep-exp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authorize(tok); err != nil {
		t.Fatalf("initial authorize: %v", err)
	}

	// Force immediate expiration in memory
	s.mu.Lock()
	s.grants[view.ID].ExpiresAt = time.Now().UTC().Add(-time.Second)
	s.mu.Unlock()

	if _, err := s.Authorize(tok); err == nil {
		t.Fatal("expired grant must be rejected on Authorize")
	}
	if _, ok := s.RecordByID(view.ID); ok {
		t.Fatal("expired grant must be rejected on RecordByID")
	}
}
