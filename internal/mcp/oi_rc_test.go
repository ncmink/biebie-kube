package mcp

import (
	"context"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/tools"
)

func TestOIRCThirteenToolsRegistered(t *testing.T) {
	if len(tools.Names) != 13 {
		t.Fatalf("tools.Names = %d, want 13", len(tools.Names))
	}
	want := map[domain.McpTool]bool{
		domain.McpToolGetGrantCapabilities: true,
		domain.McpToolListSharedClusters:   true,
		domain.McpToolListResources:        true,
		domain.McpToolGetResourceSummary:   true,
		domain.McpToolExplainResource:      true,
		domain.McpToolGetRelatedResources:  true,
		domain.McpToolGetResourceEvents:    true,
		domain.McpToolGetResourceMetrics:   true,
		domain.McpToolGetClusterSummary:    true,
		domain.McpToolGetNodeCapacity:      true,
		domain.McpToolGetCertificateHealth: true,
		domain.McpToolGetGitopsStatus:      true,
		domain.McpToolGetGitopsDrift:       true,
	}
	for _, name := range tools.Names {
		if !want[name] {
			t.Fatalf("unexpected tool %q", name)
		}
		delete(want, name)
	}
	if len(want) != 0 {
		t.Fatalf("missing tools: %v", want)
	}

	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "rc", Version: "0"}, nil)
	tools.Register(server, func(context.Context, domain.McpTool, any) (*sdkmcp.CallToolResult, any, error) {
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "{}"}}}, nil, nil
	})
	st, ct := sdkmcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "c", Version: "0"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Tools) != 13 {
		t.Fatalf("ListTools = %d, want 13", len(listed.Tools))
	}
}

func TestOIRCGitOpsPermissionsIndependent(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, statusTok := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermGitOpsArgoCD, domain.PermDeploy},
		tools: []domain.McpTool{domain.McpToolGetGitopsStatus, domain.McpToolGetGitopsDrift},
		ns:    []string{"team-a"},
	})
	resp := h.call(statusTok, domain.McpToolGetGitopsDrift, map[string]string{
		"clusterId": h.clusterID, "kind": "deployments", "namespace": "team-a", "name": "api",
	})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("drift with only status permission: %+v", resp)
	}

	_, driftTok := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermGitOpsDrift, domain.PermDeploy},
		tools: []domain.McpTool{domain.McpToolGetGitopsStatus, domain.McpToolGetGitopsDrift},
		ns:    []string{"team-a"},
	})
	resp = h.call(driftTok, domain.McpToolGetGitopsStatus, map[string]string{"clusterId": h.clusterID})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("status with only drift permission: %+v", resp)
	}
}

func TestOIRCEvidenceOnlyDoesNotEscalate(t *testing.T) {
	h := newHarness(t, harnessOptions{certs: true})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{
			domain.PermEvents, domain.PermCertHealth, domain.PermPods,
		},
		caps: []domain.McpCapability{domain.McpCapClusterScopedInventory},
		tools: []domain.McpTool{
			domain.McpToolGetResourceEvents, domain.McpToolGetCertificateHealth,
			domain.McpToolExplainResource,
		},
	})
	if resp := h.call(token, domain.McpToolGetResourceEvents, map[string]string{
		"clusterId": h.clusterID, "kind": "pods", "namespace": "team-a", "name": "p1",
	}); resp.OK || resp.Code != contract.ErrForbiddenScope && resp.Code != contract.ErrWithheldByGrant {
		// Evidence-only events must not authorize direct event tool.
		if resp.OK {
			t.Fatalf("evidence-only events authorized direct events: %+v", resp)
		}
	}
	if resp := h.call(token, domain.McpToolGetCertificateHealth, map[string]string{
		"clusterId": h.clusterID,
	}); resp.OK {
		t.Fatalf("evidence-only cert.health authorized report tool")
	}
}

func TestOIRCAllNamespaceAliasIsNeverSilentlyEmpty(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods},
		tools: []domain.McpTool{domain.McpToolListResources},
		all:   true,
	})
	resp := h.call(token, domain.McpToolListResources, map[string]string{
		"clusterId": h.clusterID, "kind": "pods", "namespace": "_all",
	})
	if resp.OK || resp.Code != contract.ErrInvalidInput {
		t.Fatalf("_all response = %+v", resp)
	}
}

func TestOIRCListSharedClustersHasExplicitNamespaceScope(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods},
		tools: []domain.McpTool{domain.McpToolListSharedClusters},
		all:   true,
	})
	resp := h.call(token, domain.McpToolListSharedClusters, nil)
	if !resp.OK {
		t.Fatalf("response = %+v", resp)
	}
	body := string(resp.Data)
	if !strings.Contains(body, `"namespaceScope":{"mode":"all","allowed":[]}`) {
		t.Fatalf("missing explicit namespace scope: %s", body)
	}
}

func TestOIRCUIDMismatchIsNotStaleEpoch(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermDeploy},
		tools: []domain.McpTool{domain.McpToolGetResourceSummary},
	})
	resp := h.call(token, domain.McpToolGetResourceSummary, map[string]string{
		"clusterId": h.clusterID, "kind": "deployments", "namespace": "team-a",
		"name": "web", "expectedUid": "wrong-uid",
	})
	if resp.OK || resp.Code != contract.ErrResourceIdentityMismatch {
		t.Fatalf("response = %+v", resp)
	}
}
