package mcp

import (
	"encoding/base64"
	"strings"
	"testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/remote"
)

func TestServiceRemoteCascadeOnGrantRevoke(t *testing.T) {
	dir := t.TempDir()
	grants, err := grant.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	remoteStore, err := remote.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(nil, nil, nil, nil, nil, nil, nil, grants, remoteStore)
	svc.SetEnabled(true)

	view, _, err := grants.Create(domain.McpGrantInput{
		ClientLabel:    "remote",
		ClusterID:      "c1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
	}, "epoch")
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.EnableRemotePublication(domain.McpRemotePublicationInput{GrantID: view.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(created.Bearer, domain.McpRemoteBearerPrefix) {
		t.Fatalf("bearer %q", created.Bearer)
	}
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(created.Bearer, domain.McpRemoteBearerPrefix))
	if err != nil {
		t.Fatal(err)
	}

	if !svc.RevokeGrant(view.ID) {
		t.Fatal("revoke grant")
	}
	if _, _, err := svc.AuthorizeRemote(secret); err == nil {
		t.Fatal("remote bearer should be gone with grant")
	}
	if len(svc.ListRemotePublications()) != 0 {
		t.Fatal("expected no publications")
	}
}