package export

import "time"

// NodeUsageNotExposed marks live Node usage as outside this release's MCP
// surface. No grant permission unlocks it, so it is not withheld_by_grant;
// capacity, requests and limits are unaffected.
const NodeUsageNotExposed = "not_exposed"

// NodeCapacityResult is the get_node_capacity payload.
type NodeCapacityResult struct {
	SchemaVersion      string               `json:"schemaVersion"`
	ClusterID          string               `json:"clusterId"`
	SessionEpoch       string               `json:"sessionEpoch,omitempty"`
	Items              []ExportNodeCapacity `json:"items"`
	UnscheduledPods    *int                 `json:"unscheduledPods"`
	UnscheduledGPUPods *int                 `json:"unscheduledGpuPods,omitempty"`
	Coverage           CoverageEnvelope     `json:"coverage"`
	ObservedAt         time.Time            `json:"observedAt"`
	AccountingNote     string               `json:"accountingNote,omitempty"`
	RequestAccounting  string               `json:"requestAccounting,omitempty"`
	NodeUsageMetrics   string               `json:"nodeUsageMetrics,omitempty"`
}

type ExportNodeCapacity struct {
	Name                   string              `json:"name"`
	Ready                  bool                `json:"ready"`
	Cordoned               bool                `json:"cordoned"`
	CPUAllocatableMilli    int64               `json:"cpuAllocatableMilli"`
	CPURequestMilli        int64               `json:"cpuRequestMilli"`
	CPULimitMilli          int64               `json:"cpuLimitMilli"`
	CPUUsedMilli           *int64              `json:"cpuUsedMilli"`
	MemoryAllocatableBytes int64               `json:"memoryAllocatableBytes"`
	MemoryRequestBytes     int64               `json:"memoryRequestBytes"`
	MemoryLimitBytes       int64               `json:"memoryLimitBytes"`
	MemoryUsedBytes        *int64              `json:"memoryUsedBytes"`
	PodsUsed               int                 `json:"podsUsed"`
	MaxPods                int                 `json:"maxPods"`
	Accelerators           []ExportAccelerator `json:"accelerators,omitempty"`
}

// ExportAccelerator is one legacy extended resource (not utilization).
type ExportAccelerator struct {
	Name        string `json:"name"`
	Allocatable int64  `json:"allocatable"`
	Requested   int64  `json:"requested"`
}
