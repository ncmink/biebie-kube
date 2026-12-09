package mcp

import (
	"testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
)

func TestOI06MissingGitOpsPermissions(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermDeploy},
		tools: []domain.McpTool{domain.McpToolGetGitopsStatus, domain.McpToolGetGitopsDrift},
	})
	resp := h.call(token, domain.McpToolGetGitopsStatus, map[string]string{"clusterId": h.clusterID})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("status: %+v", resp)
	}
	resp = h.call(token, domain.McpToolGetGitopsDrift, map[string]string{
		"clusterId": h.clusterID, "kind": "deployments", "namespace": "team-a", "name": "api",
	})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("drift: %+v", resp)
	}
}

func TestOI06DriftRejectsSecretAndConfigMap(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermGitOpsDrift, domain.PermConfigMaps},
		tools: []domain.McpTool{domain.McpToolGetGitopsDrift},
	})
	resp := h.call(token, domain.McpToolGetGitopsDrift, map[string]string{
		"clusterId": h.clusterID, "kind": "configmaps", "namespace": "team-a", "name": "cfg",
	})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("configmap drift: %+v", resp)
	}
}

func TestOI06ExistingGrantUnchanged(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	view, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods},
		tools: []domain.McpTool{domain.McpToolListResources},
	})
	for _, tool := range []domain.McpTool{domain.McpToolGetGitopsStatus, domain.McpToolGetGitopsDrift} {
		if containsTool(view.Tools, tool) {
			t.Fatalf("legacy grant must not include %s", tool)
		}
	}
	resp := h.call(token, domain.McpToolGetGitopsStatus, map[string]string{"clusterId": h.clusterID})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("resp %+v", resp)
	}
}
