package mcp

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/remote"
)

func TestBridgeRejectsRemoteBearer(t *testing.T) {
	dir := t.TempDir()
	grants, _ := grant.NewStore(dir)
	remoteStore, _ := remote.NewStore(dir)
	svc := NewService(nil, nil, nil, nil, nil, nil, nil, grants, remoteStore)
	svc.SetEnabled(true)
	view, _, _ := grants.Create(domain.McpGrantInput{
		ClientLabel:    "t",
		ClusterID:      "c",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
	}, "e")
	created, _ := svc.EnableRemotePublication(domain.McpRemotePublicationInput{GrantID: view.ID})
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(created.Bearer, domain.McpRemoteBearerPrefix))
	if err != nil {
		t.Fatal(err)
	}
	resp := svc.Serve(context.Background(), secret, domain.McpToolListSharedClusters, nil)
	if resp.OK || resp.Code != contract.ErrUnauthorized {
		t.Fatalf("resp %+v", resp)
	}
}