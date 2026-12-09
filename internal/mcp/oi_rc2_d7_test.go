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

func TestRC2NodeCapacityFieldsSurviveEveryAuthorizedCombination(t *testing.T) {
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-a"}, Status: corev1.NodeStatus{
		Allocatable: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("4"),
			corev1.ResourceMemory: resource.MustParse("8Gi"),
			corev1.ResourcePods:   resource.MustParse("110"),
		},
	}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "team-a"}, Spec: corev1.PodSpec{
		NodeName: "node-a",
		Containers: []corev1.Container{{Name: "c", Image: "pause", Resources: corev1.ResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("250m")},
			Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")},
		}}},
	}}
	for _, tc := range []struct {
		name          string
		perms         []domain.McpResourcePermissionID
		all           bool
		unschedHidden bool
	}{
		{"capacity+nodes+inventory (live test grant)", []domain.McpResourcePermissionID{domain.PermNodeCapacity, domain.PermNodes}, false, true},
		{"plus pods in all namespaces", []domain.McpResourcePermissionID{domain.PermNodeCapacity, domain.PermNodes, domain.PermPods}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, harnessOptions{extraObjects: []runtime.Object{node, pod}})
			_, token := h.grant(grantSpec{
				perms: tc.perms,
				caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
				all:   tc.all,
				tools: []domain.McpTool{domain.McpToolGetNodeCapacity},
			})
			resp := h.call(token, domain.McpToolGetNodeCapacity, map[string]string{"clusterId": h.clusterID, "nodeName": "node-a"})
			if !resp.OK {
				t.Fatalf("capacity: %+v", resp)
			}
			var out export.NodeCapacityResult
			if err := json.Unmarshal(resp.Data, &out); err != nil {
				t.Fatal(err)
			}
			if len(out.Items) != 1 {
				t.Fatalf("items = %+v", out.Items)
			}
			n := out.Items[0]
			if n.CPUAllocatableMilli != 4000 || n.CPURequestMilli != 250 || n.CPULimitMilli != 500 ||
				n.MemoryAllocatableBytes == 0 || n.MaxPods != 110 || n.PodsUsed != 1 {
				t.Fatalf("capacity fields withheld or wrong: %+v", n)
			}
			// Live usage is outside this release, and no permission unlocks it.
			if n.CPUUsedMilli != nil || n.MemoryUsedBytes != nil || out.NodeUsageMetrics != export.NodeUsageNotExposed {
				t.Fatalf("usage = cpu %v mem %v state %q", n.CPUUsedMilli, n.MemoryUsedBytes, out.NodeUsageMetrics)
			}
			for _, w := range out.Coverage.Withheld {
				if w.Scope != "unscheduledPods" || w.Code != contract.ErrWithheldByGrant {
					t.Fatalf("unexpected withheld scope %+v", w)
				}
			}
			if hidden := out.UnscheduledPods == nil; hidden != tc.unschedHidden {
				t.Fatalf("unscheduledPods hidden=%v want %v", hidden, tc.unschedHidden)
			}
		})
	}
}

func TestRC2EventsNextStepOnlyRequestsAccessWhenWithheld(t *testing.T) {
	report := func(withheld ...string) domain.IncidentReport {
		return domain.IncidentReport{
			Coverage: domain.IncidentCoverage{State: domain.CoverageComplete, Withheld: withheld},
			Findings: []domain.IncidentFinding{{
				RuleID: "pod.crashloop", NextSteps: []string{"Open previous container logs", "Check recent warning events"},
			}},
		}
	}
	steps := func(r domain.IncidentReport) []string { return export.ExplainFromReport(r).Findings[0].NextSteps }

	granted := steps(report())
	if len(granted) != 2 || granted[1] != "review_warning_events" {
		t.Fatalf("events granted: %v", granted)
	}
	withheld := steps(report("Events"))
	if len(withheld) != 2 || withheld[1] != "request_events_access" {
		t.Fatalf("events withheld: %v", withheld)
	}
	other := steps(report("Certificate health"))
	if other[1] != "review_warning_events" {
		t.Fatalf("an unrelated withheld scope must not ask for events access: %v", other)
	}
}
