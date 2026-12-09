package mcp

import (
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
)

func TestClusterSummaryPodsOnlyNeverListsNodes(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	h.log.reset()
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods},
		tools: []domain.McpTool{domain.McpToolGetClusterSummary},
	})
	resp := h.call(token, domain.McpToolGetClusterSummary, map[string]string{"clusterId": h.clusterID})
	if !resp.OK {
		t.Fatalf("summary: %+v", resp)
	}
	h.mustNotIssue("list", "nodes")
	var payload export.ClusterSummaryResult
	_ = json.Unmarshal(resp.Data, &payload)
	if payload.Nodes != nil {
		t.Fatalf("nodes section must be withheld: %+v", payload.Nodes)
	}
}

func TestEvidenceOnlyEventsDoNotPopulateWarnings(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermEvents},
		tools: []domain.McpTool{domain.McpToolGetClusterSummary},
	})
	resp := h.call(token, domain.McpToolGetClusterSummary, map[string]string{"clusterId": h.clusterID})
	var payload export.ClusterSummaryResult
	_ = json.Unmarshal(resp.Data, &payload)
	if payload.RecentWarnings != nil {
		t.Fatalf("evidence-only must not yield warnings aggregate: %+v", payload.RecentWarnings)
	}
}

func TestNodeCapacityRequiresCapacityPermission(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{
			domain.PermNodes,
		},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		tools: []domain.McpTool{domain.McpToolGetNodeCapacity},
	})
	resp := h.call(token, domain.McpToolGetNodeCapacity, map[string]string{"clusterId": h.clusterID})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("expected forbidden without nodes.capacity: %+v", resp)
	}
}

func TestNodeCapacityExportsNoPodNames(t *testing.T) {
	h := newHarness(t, harnessOptions{extraObjects: []runtime.Object{
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-a"}, Status: corev1.NodeStatus{
			Allocatable: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("4"),
				corev1.ResourceMemory:   resource.MustParse("8Gi"),
				corev1.ResourcePods:     resource.MustParse("110"),
			},
		}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "secret-name-leak", Namespace: "team-b"}, Spec: corev1.PodSpec{
			NodeName: "node-a",
			Containers: []corev1.Container{{Name: "c", Image: "pause", Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m")},
			}}},
		}},
	}})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{
			domain.PermNodeCapacity, domain.PermNodes,
		},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		all:   true,
		tools: []domain.McpTool{domain.McpToolGetNodeCapacity},
	})
	resp := h.call(token, domain.McpToolGetNodeCapacity, map[string]string{"clusterId": h.clusterID})
	if !resp.OK {
		t.Fatalf("capacity: %+v", resp)
	}
	raw := string(resp.Data)
	if containsString(raw, "secret-name-leak") || containsString(raw, "team-b") {
		t.Fatalf("leaked pod identity: %s", raw)
	}
}

func containsString(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && (s == sub || len(s) > 0 && stringContains(s, sub))
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}