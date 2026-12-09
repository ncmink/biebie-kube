package export

import "time"

// MetricsResult is the get_resource_metrics payload.
type MetricsResult struct {
	SchemaVersion string           `json:"schemaVersion"`
	ClusterID     string           `json:"clusterId"`
	Kind          string           `json:"kind"`
	Namespace     string           `json:"namespace,omitempty"`
	MetricsState  string           `json:"metricsState"`
	Items         []MetricSample   `json:"items"`
	Coverage      CoverageEnvelope `json:"coverage"`
	ObservedAt    time.Time        `json:"observedAt"`
	Source        string           `json:"source,omitempty"`
	CacheAgeSec   *int64           `json:"cacheAgeSec,omitempty"`
}

type MetricSample struct {
	Name      string              `json:"name"`
	Namespace string              `json:"namespace,omitempty"`
	UID       string              `json:"uid,omitempty"`
	SampleState string            `json:"sampleState,omitempty"`
	SampledAt *time.Time          `json:"sampledAt,omitempty"`
	WindowSec *int64              `json:"windowSec,omitempty"`
	CPUUsedMilli    *int64        `json:"cpuUsedMilli,omitempty"`
	MemoryUsedBytes *int64        `json:"memoryUsedBytes,omitempty"`
	CPURequestMilli    *int64     `json:"cpuRequestMilli,omitempty"`
	MemoryRequestBytes *int64     `json:"memoryRequestBytes,omitempty"`
	CPULimitMilli      *int64     `json:"cpuLimitMilli,omitempty"`
	MemoryLimitBytes   *int64     `json:"memoryLimitBytes,omitempty"`
	Containers         []ContainerMetricSample `json:"containers,omitempty"`
}

type ContainerMetricSample struct {
	Name              string `json:"name"`
	CPUUsedMilli      *int64 `json:"cpuUsedMilli,omitempty"`
	MemoryUsedBytes   *int64 `json:"memoryUsedBytes,omitempty"`
	SampleState       string `json:"sampleState,omitempty"`
}