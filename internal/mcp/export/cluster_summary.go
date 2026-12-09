package export

import "time"

const MaxEvaluatedNamespaces = 10

// ClusterSummaryResult is the get_cluster_summary payload.
type ClusterSummaryResult struct {
	SchemaVersion  string                  `json:"schemaVersion"`
	ClusterID      string                  `json:"clusterId"`
	Environment    string                  `json:"environment,omitempty"`
	ServerVersion  string                  `json:"serverVersion,omitempty"`
	SessionEpoch   string                  `json:"sessionEpoch,omitempty"`
	NamespaceScope SummaryNamespaceScope   `json:"namespaceScope"`
	Nodes          *SummaryNodesSection    `json:"nodes,omitempty"`
	Workloads      map[string]HealthRollup `json:"workloads,omitempty"`
	PodMetrics     *SummaryPodMetrics      `json:"podMetrics,omitempty"`
	RecentWarnings *SummaryWarningCount    `json:"recentWarnings,omitempty"`
	Coverage       CoverageEnvelope        `json:"coverage"`
	ObservedAt     time.Time               `json:"observedAt"`
	AccountingNote string                  `json:"accountingNote,omitempty"`
}

type SummaryNamespaceScope struct {
	Mode                  string   `json:"mode"`
	EvaluatedNamespaces   []string `json:"evaluatedNamespaces,omitempty"`
	EvaluatedCount        int      `json:"evaluatedCount"`
	GrantedNamespaceCount int      `json:"grantedNamespaceCount,omitempty"`
}

type SummaryNodesSection struct {
	Total int `json:"total"`
	Ready int `json:"ready"`
}

// HealthRollup counts one workload kind from a bounded scan.
//
// Total is the number of objects observed and is kept for compatibility.
// ExactTotal is set only when every authorized page was read; otherwise it is
// null and LowerBound is the most that can be claimed. Collection is
// "complete", "truncated" (more pages remain) or "incomplete" (a list failed).
// Health buckets describe the scanned objects only.
type HealthRollup struct {
	Total          int    `json:"total"`
	Scanned        int    `json:"scanned"`
	ExactTotal     *int   `json:"exactTotal"`
	LowerBound     int    `json:"lowerBound"`
	Exact          bool   `json:"exact"`
	Truncated      bool   `json:"truncated,omitempty"`
	RemainingPages bool   `json:"remainingPages,omitempty"`
	Collection     string `json:"collection"`
	CountSemantics string `json:"countSemantics"`
	// ScanBudget keeps its original wire name for compatibility; it is the
	// per-list limit, which Budget describes precisely.
	ScanBudget  int          `json:"scanBudgetPerNamespace"`
	Budget      RollupBudget `json:"budget"`
	Healthy     int          `json:"healthy"`
	Progressing int          `json:"progressing"`
	Warning     int          `json:"warning"`
	Critical    int          `json:"critical"`
	Unknown     int          `json:"unknown"`
}

// RollupBudget states how one kind's rollup was bounded. Each list reads at
// most LimitPerList objects and is never continued.
type RollupBudget struct {
	LimitPerList int `json:"limitPerList"`
	// Scope is "per_namespace" (one list per granted namespace) or
	// "cluster_wide" (a single list across all namespaces).
	Scope      string `json:"scope"`
	Lists      int    `json:"lists"`
	MaxObjects int    `json:"maxObjects"`
}

type SummaryPodMetrics struct {
	MetricsState      string `json:"metricsState"`
	CPUUsedMilli      *int64 `json:"cpuUsedMilli,omitempty"`
	MemoryUsedBytes   *int64 `json:"memoryUsedBytes,omitempty"`
	SampledNamespaces int    `json:"sampledNamespaces"`
	Partial           bool   `json:"partial,omitempty"`
}

type SummaryWarningCount struct {
	Count   int    `json:"count"`
	Partial bool   `json:"partial,omitempty"`
	Scope   string `json:"scope"`
}
