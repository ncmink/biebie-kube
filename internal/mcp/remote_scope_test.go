package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/remote"
)

func TestRemoteScopeDenials(t *testing.T) {
	dir := t.TempDir()
	grants, _ := grant.NewStore(dir)
	remoteStore, _ := remote.NewStore(dir)
	svc := NewService(nil, nil, nil, nil, nil, nil, nil, grants, remoteStore)
	svc.SetEnabled(true)
	view, token, err := grants.Create(domain.McpGrantInput{
		ClientLabel:    "scope",
		ClusterID:      "cluster-a",
		Namespaces:     []string{"allowed"},
		Tools:          []domain.McpTool{domain.McpToolListResources},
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
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(created.Bearer, domain.McpRemoteBearerPrefix))
	if err != nil {
		t.Fatal(err)
	}

	grantFile := base64.StdEncoding.EncodeToString(token)
	if _, _, _, err := svc.AuthorizeHTTPBearer(grantFile); err == nil {
		t.Fatal("local grant token accepted on HTTP")
	}
	if _, _, _, err := svc.AuthorizeHTTPBearer(domain.McpRemoteBearerPrefix + base64.RawURLEncoding.EncodeToString(token)); err == nil {
		t.Fatal("local grant bytes accepted when prefixed")
	}

	rec, ok := grants.RecordByID(view.ID)
	if !ok {
		t.Fatal("grant missing")
	}
	cases := []struct {
		name string
		raw  string
	}{
		{"other cluster", `{"clusterId":"cluster-b","kind":"pods","namespace":"allowed"}`},
		{"other namespace", `{"clusterId":"cluster-a","kind":"pods","namespace":"denied"}`},
		{"other kind", `{"clusterId":"cluster-a","kind":"secrets","namespace":"allowed"}`},
	}
	for _, tc := range cases {
		resp := svc.listResources(context.Background(), rec, json.RawMessage(tc.raw))
		if resp.OK || resp.Code != contract.ErrForbiddenScope {
			t.Fatalf("%s: %+v", tc.name, resp)
		}
	}
	if _, _, err := remoteStore.Authorize(secret); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteMissingInvalidRevoked(t *testing.T) {
	dir := t.TempDir()
	grants, _ := grant.NewStore(dir)
	remoteStore, _ := remote.NewStore(dir)
	svc := NewService(nil, nil, nil, nil, nil, nil, nil, grants, remoteStore)
	if _, _, _, err := svc.AuthorizeHTTPBearer(""); err == nil {
		t.Fatal("empty bearer accepted")
	}
	if _, _, _, err := svc.AuthorizeHTTPBearer("not-a-token"); err == nil {
		t.Fatal("invalid bearer accepted")
	}
	view, _, _ := grants.Create(domain.McpGrantInput{
		ClientLabel:    "r",
		ClusterID:      "c",
		Namespaces:     []string{"default"},
		Permissions:    []domain.McpResourcePermissionID{domain.PermPods},
		DataSharingAck: true,
	}, "e")
	svc.SetEnabled(true)
	created, err := svc.EnableRemotePublication(domain.McpRemotePublicationInput{GrantID: view.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !svc.RevokeRemotePublication(created.Publication.ID) {
		t.Fatal("revoke")
	}
	if _, _, _, err := svc.AuthorizeHTTPBearer(created.Bearer); err == nil {
		t.Fatal("revoked bearer accepted")
	}
}