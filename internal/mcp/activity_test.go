package mcp

import (
	"encoding/base64"
	"strings"
	"testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/remote"
)

func TestActivityExposesTransportAndPublicationMetadata(t *testing.T) {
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

	view, localToken, err := grants.Create(domain.McpGrantInput{
		ClientLabel:    "Cursor",
		ClientPreset:   domain.McpClientCursor,
		ClusterID:      "c1",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
	}, "epoch-1")
	if err != nil {
		t.Fatal(err)
	}

	created, err := svc.EnableRemotePublication(domain.McpRemotePublicationInput{
		GrantID:     view.ID,
		LifetimeMin: 240,
	})
	if err != nil {
		t.Fatal(err)
	}
	remoteSecret, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(created.Bearer, domain.McpRemoteBearerPrefix))
	if err != nil {
		t.Fatal(err)
	}

	// Simulate audit events recorded via dispatch metadata
	svc.audit.RecordEvent(grant.AuditEntry{
		GrantID:     view.ID,
		Transport:   "bridge",
		ClientLabel: "Cursor",
		Tool:        domain.McpToolListSharedClusters,
		ClusterID:   "c1",
		Outcome:     "ok",
	})
	svc.audit.RecordEvent(grant.AuditEntry{
		GrantID:       view.ID,
		PublicationID: created.Publication.ID,
		Transport:     "http",
		ClientLabel:   "Cursor",
		Tool:          domain.McpToolListResources,
		ClusterID:     "c1",
		Namespace:     "default",
		Kind:          "pods",
		Outcome:       "ok",
	})

	entries := svc.Activity()
	if len(entries) != 2 {
		t.Fatalf("activity len = %d, want 2", len(entries))
	}
	if entries[0].Transport != "bridge" || entries[0].PublicationID != "" {
		t.Fatalf("bridge entry = %+v", entries[0])
	}
	if entries[1].Transport != "http" || entries[1].PublicationID != created.Publication.ID {
		t.Fatalf("http entry = %+v", entries[1])
	}

	// Revoking only the remote credential must leave the local grant active
	if !svc.RevokeRemotePublication(created.Publication.ID) {
		t.Fatal("expected remote publication revoke to succeed")
	}
	if _, _, err := svc.AuthorizeRemote(remoteSecret); err == nil {
		t.Fatal("revoked remote credential must fail")
	}
	if _, err := grants.Authorize(localToken); err != nil {
		t.Fatalf("local grant credential must remain valid after remote-only revoke: %v", err)
	}
}
