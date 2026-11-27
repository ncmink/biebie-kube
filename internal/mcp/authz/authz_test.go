package authz

import (
	"testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/grant"
)

func testRecord(perms ...domain.McpResourcePermissionID) *grant.Record {
	m := make(map[domain.McpResourcePermissionID]struct{}, len(perms))
	for _, p := range perms {
		m[p] = struct{}{}
	}
	return &grant.Record{
		ContractVersion: domain.McpGrantContractVersion,
		Permissions:     m,
		Capabilities:    map[domain.McpCapability]struct{}{},
	}
}

func TestAuthorizeKindAllowedDenied(t *testing.T) {
	rec := testRecord(domain.PermPods)
	if err := AuthorizeKind(rec, domain.KindPod); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeKind(rec, domain.KindDeployment); err == nil {
		t.Fatal("expected deployment denied")
	}
}

func TestNodeRequiresClusterScoped(t *testing.T) {
	rec := testRecord(domain.PermNodes)
	if err := AuthorizeKind(rec, domain.KindNode); err == nil {
		t.Fatal("expected cluster scoped required")
	}
	rec.Capabilities[domain.McpCapClusterScopedInventory] = struct{}{}
	if err := AuthorizeKind(rec, domain.KindNode); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyContractRejected(t *testing.T) {
	rec := testRecord(domain.PermPods)
	rec.ContractVersion = "1"
	if err := AuthorizeKind(rec, domain.KindPod); err == nil {
		t.Fatal("expected legacy rejection")
	}
}