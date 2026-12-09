package incident

import (
	"strconv"

	"biebie-kube/internal/domain"
)

// Fact codes are the fixed vocabulary of structured observations. Exporters
// validate each value by its code; free-text messages never become facts.
const (
	FactContainer         = "container"
	FactContainerState    = "container_state"
	FactRestartCount      = "restart_count"
	FactExitCode          = "exit_code"
	FactTerminationReason = "termination_reason"
	FactImage             = "image"
	FactConditionType     = "condition_type"
	FactConditionStatus   = "condition_status"
	FactConditionReason   = "condition_reason"
	FactEventReason       = "event_reason"
	FactPod               = "pod"
	FactPodPhase          = "pod_phase"
	FactPodsUsed          = "pods_used"
	FactMaxPods           = "max_pods"
	FactNode              = "node"
	FactNodeReady         = "node_ready"
	FactNetworkAgent      = "network_agent_pod"
	FactAllocationFailure = "allocation_failure"
	FactGPUResource       = "gpu_resource"
	FactGPURequested      = "gpu_requested"
	FactGPUAllocatable    = "gpu_allocatable"
	FactCertNotAfter      = "cert_not_after"
	FactCSR               = "csr"
	FactCSRState          = "csr_state"
)

func fact(code, value string) domain.IncidentFact {
	return domain.IncidentFact{Code: code, Value: value}
}

func intFact(code string, value int64) domain.IncidentFact {
	return fact(code, strconv.FormatInt(value, 10))
}
