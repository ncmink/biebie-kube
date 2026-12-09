package resources

import (
	corev1 "k8s.io/api/core/v1"

	"biebie-kube/internal/domain"
)

// CapacityAccountingNotes documents shared scheduler accounting limits.
const CapacityAccountingNotes = "Uses max(sum(containers), max(initContainers)) + overhead; DRA ResourceClaims-only workloads are not counted; native sidecars follow container/init rules on supported Kubernetes versions."

// NodeCapacitySnapshot is the shared accounting result for Overview and MCP.
type NodeCapacitySnapshot struct {
	Nodes              []domain.NodeCapacity
	UnscheduledPods    int
	UnscheduledGPUPods int
	// PodsAccountingComplete is false when the pod list was truncated or unreadable.
	PodsAccountingComplete bool
	PodsRead               int
	PodsReadLimit          int
}

// BuildNodeCapacitySnapshot runs the same nodeCapacity math as the desktop Overview.
func BuildNodeCapacitySnapshot(
	nodes []corev1.Node,
	pods []corev1.Pod,
	usage map[string]corev1.ResourceList,
	podsComplete bool,
) NodeCapacitySnapshot {
	capacity, unscheduled, unscheduledGPU := nodeCapacity(nodes, pods, usage)
	return NodeCapacitySnapshot{
		Nodes:                  capacity,
		UnscheduledPods:        unscheduled,
		UnscheduledGPUPods:     unscheduledGPU,
		PodsAccountingComplete:   podsComplete,
		PodsRead:               len(pods),
	}
}