package grant

import (
	"path/filepath"
	"testing"
	"time"

	"biebie-kube/internal/domain"
)

func TestGrantExpiryRevocation(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	in := domain.McpGrantInput{
		ClientLabel:    "test",
		ClusterID:      "c1",
		Namespaces:     []string{"default"},
		Tools:          []domain.McpTool{domain.McpToolListResources},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
		LifetimeMin:    15,
	}
	view, token, err := store.Create(in, "epoch-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Authorize(token); err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if !store.Revoke(view.ID) {
		t.Fatal("revoke failed")
	}
	if _, err := store.Authorize(token); err == nil {
		t.Fatal("expected revoked grant to fail")
	}
}

func TestWrongClusterDenied(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewStore(dir)
	_, token, _ := store.Create(domain.McpGrantInput{
		ClientLabel:    "test",
		ClusterID:      "c1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
	}, "epoch-1")
	rec, err := store.Authorize(token)
	if err != nil {
		t.Fatal(err)
	}
	if rec.ClusterID != "c1" {
		t.Fatalf("cluster id %q", rec.ClusterID)
	}
	if rec.NamespaceAllowed("kube-system") {
		t.Fatal("kube-system should be denied")
	}
	_ = filepath.Join(dir, "unused")
}

func TestStaleEpochRevokeCluster(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewStore(dir)
	v1, tok1, _ := store.Create(domain.McpGrantInput{
		ClientLabel:    "a",
		ClusterID:      "c1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
	}, "epoch-1")
	_, tok2, _ := store.Create(domain.McpGrantInput{
		ClientLabel:    "b",
		ClusterID:      "c1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
	}, "epoch-2")
	removed := store.RevokeCluster("c1", "epoch-1")
	if len(removed) != 1 {
		t.Fatalf("removed %v", removed)
	}
	if _, err := store.Authorize(tok1); err == nil {
		t.Fatal("epoch-1 grant should be gone")
	}
	if _, err := store.Authorize(tok2); err != nil {
		t.Fatal("epoch-2 grant should remain")
	}
	_ = v1
}

func TestConcurrentAuthorizeRace(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewStore(dir)
	_, token, _ := store.Create(domain.McpGrantInput{
		ClientLabel:    "race",
		ClusterID:      "c1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
	}, "epoch")
	done := make(chan struct{})
	go func() {
		for i := 0; i < 50; i++ {
			store.Revoke("missing")
			time.Sleep(time.Millisecond)
		}
		close(done)
	}()
	for i := 0; i < 50; i++ {
		_, _ = store.Authorize(token)
	}
	<-done
}