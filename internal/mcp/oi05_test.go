package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
)

func oi05BasePerms() []domain.McpResourcePermissionID {
	return []domain.McpResourcePermissionID{
		domain.PermCertHealthRead, domain.PermNodes,
	}
}

func TestOI05EvidenceOnlyCannotCallReportTool(t *testing.T) {
	h := newHarness(t, harnessOptions{certs: true})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermCertHealth, domain.PermNodes},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		tools: []domain.McpTool{domain.McpToolGetCertificateHealth},
	})
	h.log.reset()
	resp := h.call(token, domain.McpToolGetCertificateHealth, map[string]string{"clusterId": h.clusterID})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("resp = %+v", resp)
	}
	if h.log.issued("list", "nodes") || h.log.issued("list", "certificatesigningrequests") {
		t.Fatalf("denied call must not collect: %v", h.log.snapshot())
	}
}

func TestOI05MissingReportPermission(t *testing.T) {
	h := newHarness(t, harnessOptions{certs: true})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNodes},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		tools: []domain.McpTool{domain.McpToolGetCertificateHealth},
	})
	resp := h.call(token, domain.McpToolGetCertificateHealth, map[string]string{"clusterId": h.clusterID})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestOI05MissingClusterScopedInventory(t *testing.T) {
	h := newHarness(t, harnessOptions{certs: true})
	_, _, err := h.grants.Create(domain.McpGrantInput{
		ClientLabel:    "agent",
		ClusterID:      h.clusterID,
		Namespaces:     []string{"team-a"},
		Tools:          []domain.McpTool{domain.McpToolGetCertificateHealth},
		Permissions:    oi05BasePerms(),
		CredentialMode: domain.McpCredentialModeLocal,
		DataSharingAck: true,
		LifetimeMin:    15,
	}, h.mgr.SessionEpoch(h.clusterID))
	if err == nil {
		t.Fatal("expected grant creation to reject cert.health.read without cluster_scoped_inventory")
	}
}

func TestOI05NodeIdentityWithheldWithoutNodesPermission(t *testing.T) {
	h := newHarness(t, harnessOptions{certs: true})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermCertHealthRead},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		tools: []domain.McpTool{domain.McpToolGetCertificateHealth},
	})
	resp := h.call(token, domain.McpToolGetCertificateHealth, map[string]string{"clusterId": h.clusterID})
	if !resp.OK {
		t.Fatalf("resp = %+v", resp)
	}
	var payload export.CertHealthResult
	if err := json.Unmarshal(resp.Data, &payload); err != nil {
		t.Fatal(err)
	}
	raw := string(resp.Data)
	if strings.Contains(raw, `"nodeName"`) && !strings.Contains(raw, `"nodeName":""`) {
		for _, n := range payload.Nodes {
			if n.NodeName != "" || n.DisplayName != "" {
				t.Fatalf("node identity must be withheld: %+v", n)
			}
		}
	}
}

func TestOI05NodeFilterRequiresNodesPermission(t *testing.T) {
	h := newHarness(t, harnessOptions{certs: true})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermCertHealthRead},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		tools: []domain.McpTool{domain.McpToolGetCertificateHealth},
	})
	resp := h.call(token, domain.McpToolGetCertificateHealth, map[string]string{
		"clusterId": h.clusterID, "nodeName": "worker-a",
	})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestOI05ExistingGrantGainsNoNewTool(t *testing.T) {
	h := newHarness(t, harnessOptions{certs: true})
	view, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods},
		tools: []domain.McpTool{domain.McpToolListResources},
	})
	if containsTool(view.Tools, domain.McpToolGetCertificateHealth) {
		t.Fatal("legacy grant must not include certificate health tool")
	}
	resp := h.call(token, domain.McpToolGetCertificateHealth, map[string]string{"clusterId": h.clusterID})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("resp = %+v", resp)
	}
}

func containsTool(tools []domain.McpTool, want domain.McpTool) bool {
	for _, t := range tools {
		if t == want {
			return true
		}
	}
	return false
}