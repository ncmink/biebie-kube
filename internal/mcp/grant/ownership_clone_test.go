package grant

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"biebie-kube/internal/domain"
)

func TestLocklessInstanceCannotWriteCredentialFiles(t *testing.T) {
	dir := t.TempDir()
	primary, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()
	if !primary.InstanceOwned() {
		t.Fatal("primary must own the MCP directory")
	}
	view, _, err := primary.Create(baseGrantInput(), "ep")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, view.ID+".token"))
	if err != nil {
		t.Fatal(err)
	}

	secondary, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer secondary.Close()
	if secondary.InstanceOwned() {
		t.Fatal("secondary must not own the MCP directory")
	}

	if _, _, err := secondary.Create(baseGrantInput(), "ep"); !errors.Is(err, ErrNotInstanceOwner) {
		t.Fatalf("lock-less local Create err = %v, want ErrNotInstanceOwner", err)
	}
	remoteIn := baseGrantInput()
	remoteIn.CredentialMode = domain.McpCredentialModeRemote
	remoteView, _, err := secondary.Create(remoteIn, "ep")
	if err != nil {
		t.Fatalf("remote-only grant needs no file and must still work: %v", err)
	}
	if _, _, err := secondary.IssueLocalCredential(remoteView.ID); !errors.Is(err, ErrNotInstanceOwner) {
		t.Fatalf("lock-less IssueLocalCredential err = %v, want ErrNotInstanceOwner", err)
	}

	entries, _ := os.ReadDir(dir)
	tokens := 0
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".token" {
			tokens++
		}
	}
	if tokens != 1 {
		t.Fatalf("token files on disk = %d, want only the primary's", tokens)
	}
	after, err := os.ReadFile(filepath.Join(dir, view.ID+".token"))
	if err != nil || string(after) != string(before) {
		t.Fatal("primary credential file was modified by lock-less instance")
	}
}

func TestExpiredGrantIsNotReturnedForDispatch(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	view, tok, err := s.Create(baseGrantInput(), "ep")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.grants[view.ID].ExpiresAt = time.Now().UTC().Add(-time.Second)
	s.mu.Unlock()
	if _, ok := s.RecordByID(view.ID); ok {
		t.Fatal("expired grant returned by RecordByID")
	}
	if _, err := s.Authorize(tok); err == nil {
		t.Fatal("expired grant authorized")
	}
}

func TestSecretFreeCloneCannotMutateStoreAuthorization(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	view, tok, err := s.Create(baseGrantInput(), "ep")
	if err != nil {
		t.Fatal(err)
	}

	clone, ok := s.RecordByID(view.ID)
	if !ok {
		t.Fatal("record missing")
	}
	clone.Namespaces["kube-system"] = struct{}{}
	clone.Permissions[domain.PermNodes] = struct{}{}
	clone.Capabilities[domain.McpCapClusterScopedInventory] = struct{}{}
	clone.Tools["future_tool"] = struct{}{}
	clone.AllNamespaces = true
	clone.Revoked = true

	authClone, err := s.Authorize(tok)
	if err != nil {
		t.Fatalf("mutating a clone must not revoke the stored grant: %v", err)
	}
	authClone.Permissions[domain.PermDeploy] = struct{}{}

	fresh, _ := s.RecordByID(view.ID)
	if fresh.NamespaceAllowed("kube-system") || fresh.AllNamespaces {
		t.Fatal("clone mutation expanded stored namespace scope")
	}
	if fresh.HasPermission(domain.PermNodes) || fresh.HasPermission(domain.PermDeploy) {
		t.Fatal("clone mutation expanded stored permissions")
	}
	if fresh.ClusterScopedReads() || fresh.AllowsTool("future_tool") {
		t.Fatal("clone mutation expanded stored capabilities or tools")
	}
	if len(fresh.Token) != 0 || len(authClone.Token) != 0 {
		t.Fatal("clones must not carry local secret bytes")
	}
}
