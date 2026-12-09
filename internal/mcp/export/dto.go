package export

import "time"

// ResourceSummary is a safe MCP projection of one Kubernetes object.
// Base metadata and Phase-1 top-level fields remain backward-compatible; richer
// kind-specific fields use positive typed allowlists and gate cross-resource
// references through ProjectionScope.
type ResourceSummary struct {
	SchemaVersion string             `json:"schemaVersion"`
	Kind          string             `json:"kind"`
	Namespace     string             `json:"namespace,omitempty"`
	Name          string             `json:"name"`
	UID           string             `json:"uid"`
	CreatedAt     time.Time          `json:"createdAt"`
	Terminating   bool               `json:"terminating,omitempty"`
	Health        string             `json:"health"`
	Status        string             `json:"status,omitempty"`
	Ready         string             `json:"ready,omitempty"`
	Restarts      int64              `json:"restarts,omitempty"`
	Replicas      *Replica           `json:"replicas,omitempty"`
	Containers    []ContainerSummary `json:"containers,omitempty"`
	SafeLabels    map[string]string  `json:"safeLabels,omitempty"`
	// WithheldRefs names relationship fields omitted because this grant lacks
	// permission or namespace scope for the referenced target resource.
	WithheldRefs []string `json:"withheldRefs,omitempty"`

	Pod           *PodSummaryDetails           `json:"pod,omitempty"`
	Workload      *WorkloadSummaryDetails      `json:"workload,omitempty"`
	HPA           *HPASummaryDetails           `json:"hpa,omitempty"`
	PDB           *PDBSummaryDetails           `json:"pdb,omitempty"`
	ConfigMap     *ConfigMapSummaryDetails     `json:"configMap,omitempty"`
	Service       *ServiceSummaryDetails       `json:"service,omitempty"`
	Ingress       *IngressSummaryDetails       `json:"ingress,omitempty"`
	EndpointSlice *EndpointSliceSummaryDetails `json:"endpointSlice,omitempty"`
	NetworkPolicy *NetworkPolicySummaryDetails `json:"networkPolicy,omitempty"`
	PVC           *PVCSummaryDetails           `json:"pvc,omitempty"`
	PV            *PVSummaryDetails            `json:"pv,omitempty"`
	StorageClass  *StorageClassSummaryDetails  `json:"storageClass,omitempty"`
	Node          *NodeSummaryDetails          `json:"node,omitempty"`
	NamespaceInfo *NamespaceSummaryDetails     `json:"namespaceInfo,omitempty"`
	Event         *EventSummaryDetails         `json:"event,omitempty"`
}

type Replica struct {
	Desired     int32 `json:"desired"`
	Ready       int32 `json:"ready"`
	Current     int32 `json:"current,omitempty"`
	Updated     int32 `json:"updated,omitempty"`
	Available   int32 `json:"available,omitempty"`
	Unavailable int32 `json:"unavailable,omitempty"`
}

type ResourceLink struct {
	Kind      string `json:"kind"`
	APIGroup  string `json:"apiGroup,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

type SafeCondition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type ResourceQuantities struct {
	CPU    string           `json:"cpu,omitempty"`
	Memory string           `json:"memory,omitempty"`
	Pods   string           `json:"pods,omitempty"`
	GPU    map[string]int64 `json:"gpu,omitempty"`
}

type ContainerSummary struct {
	Name     string `json:"name"`
	Image    string `json:"image,omitempty"`
	Init     bool   `json:"init,omitempty"`
	Ready    bool   `json:"ready"`
	Restarts int64  `json:"restarts"`
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
	// ExitCode and FinishedAt describe the current terminated state; the Last*
	// fields describe the previous instance. Reasons are normalized enums
	// ("unknown" when Kubernetes gave none); messages are never exported.
	ExitCode              *int32              `json:"exitCode,omitempty"`
	FinishedAt            *time.Time          `json:"finishedAt,omitempty"`
	LastTerminationReason string              `json:"lastTerminationReason,omitempty"`
	LastExitCode          *int32              `json:"lastExitCode,omitempty"`
	LastFinishedAt        *time.Time          `json:"lastFinishedAt,omitempty"`
	Requests              *ResourceQuantities `json:"requests,omitempty"`
	Limits                *ResourceQuantities `json:"limits,omitempty"`
}

type PodVolumeSummary struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type PodSummaryDetails struct {
	Phase        string             `json:"phase,omitempty"`
	QOSClass     string             `json:"qosClass,omitempty"`
	NodeName     string             `json:"nodeName,omitempty"`
	ControlledBy *ResourceLink      `json:"controlledBy,omitempty"`
	Volumes      []PodVolumeSummary `json:"volumes,omitempty"`
	Conditions   []SafeCondition    `json:"conditions,omitempty"`
}

type DaemonSetScheduled struct {
	Desired      int32 `json:"desired"`
	Current      int32 `json:"current"`
	Ready        int32 `json:"ready"`
	Updated      int32 `json:"updated,omitempty"`
	Available    int32 `json:"available,omitempty"`
	Misscheduled int32 `json:"misscheduled,omitempty"`
}

type JobCompletions struct {
	Desired   int32 `json:"desired"`
	Succeeded int32 `json:"succeeded"`
	Failed    int32 `json:"failed"`
	Active    int32 `json:"active"`
}

type WorkloadSummaryDetails struct {
	Strategy            string              `json:"strategy,omitempty"`
	PodManagementPolicy string              `json:"podManagementPolicy,omitempty"`
	Paused              bool                `json:"paused,omitempty"`
	Suspend             *bool               `json:"suspend,omitempty"`
	Revision            *int64              `json:"revision,omitempty"`
	ServiceName         string              `json:"serviceName,omitempty"`
	ControlledBy        *ResourceLink       `json:"controlledBy,omitempty"`
	Images              []string            `json:"images,omitempty"`
	Conditions          []SafeCondition     `json:"conditions,omitempty"`
	Scheduled           *DaemonSetScheduled `json:"scheduled,omitempty"`
	Completions         *JobCompletions     `json:"completions,omitempty"`
	DurationSec         *int64              `json:"durationSec,omitempty"`
	StartTime           *time.Time          `json:"startTime,omitempty"`
	CompletionTime      *time.Time          `json:"completionTime,omitempty"`
	Schedule            string              `json:"schedule,omitempty"`
	ConcurrencyPolicy   string              `json:"concurrencyPolicy,omitempty"`
	ActiveJobsCount     *int                `json:"activeJobsCount,omitempty"`
	LastScheduleTime    *time.Time          `json:"lastScheduleTime,omitempty"`
	LastSuccessfulTime  *time.Time          `json:"lastSuccessfulTime,omitempty"`
}

type HPAMetricSummary struct {
	Type                      string        `json:"type"`
	Name                      string        `json:"name,omitempty"`
	Container                 string        `json:"container,omitempty"`
	TargetType                string        `json:"targetType,omitempty"`
	TargetAverageUtilization  *int32        `json:"targetAverageUtilization,omitempty"`
	CurrentAverageUtilization *int32        `json:"currentAverageUtilization,omitempty"`
	TargetValue               string        `json:"targetValue,omitempty"`
	CurrentValue              string        `json:"currentValue,omitempty"`
	DescribedObject           *ResourceLink `json:"describedObject,omitempty"`
}

type HPASummaryDetails struct {
	ScaleTargetRef  *ResourceLink      `json:"scaleTargetRef,omitempty"`
	MinReplicas     *int32             `json:"minReplicas,omitempty"`
	MaxReplicas     int32              `json:"maxReplicas"`
	CurrentReplicas int32              `json:"currentReplicas"`
	DesiredReplicas int32              `json:"desiredReplicas"`
	MetricsSummary  []HPAMetricSummary `json:"metricsSummary,omitempty"`
	Conditions      []SafeCondition    `json:"conditions,omitempty"`
}

type IntOrPercentage struct {
	Type       string `json:"type"` // "integer" or "percentage"
	IntValue   *int32 `json:"intValue,omitempty"`
	Percentage string `json:"percentage,omitempty"`
}

type PDBSummaryDetails struct {
	MinAvailable       *IntOrPercentage `json:"minAvailable,omitempty"`
	MaxUnavailable     *IntOrPercentage `json:"maxUnavailable,omitempty"`
	CurrentHealthy     int32            `json:"currentHealthy"`
	DesiredHealthy     int32            `json:"desiredHealthy"`
	DisruptionsAllowed int32            `json:"disruptionsAllowed"`
	ExpectedPods       int32            `json:"expectedPods"`
}

type ConfigMapSummaryDetails struct {
	KeyCount       int   `json:"keyCount"`
	BinaryKeyCount int   `json:"binaryKeyCount"`
	TotalKeys      int   `json:"totalKeys"`
	Immutable      *bool `json:"immutable,omitempty"`
}

type ServicePortSummary struct {
	Name        string `json:"name,omitempty"`
	Port        int32  `json:"port"`
	Protocol    string `json:"protocol"`
	TargetPort  string `json:"targetPort,omitempty"`
	NodePort    int32  `json:"nodePort,omitempty"`
	AppProtocol string `json:"appProtocol,omitempty"`
}

type ServiceSummaryDetails struct {
	ServiceType              string               `json:"serviceType"`
	Ports                    []ServicePortSummary `json:"ports,omitempty"`
	HasSelector              bool                 `json:"hasSelector"`
	SelectorCount            int                  `json:"selectorCount"`
	LoadBalancerIngressCount int                  `json:"loadBalancerIngressCount,omitempty"`
	SessionAffinity          string               `json:"sessionAffinity,omitempty"`
}

type IngressBackendSummary struct {
	ServiceName string `json:"serviceName"`
	Port        string `json:"port,omitempty"`
}

type IngressSummaryDetails struct {
	IngressClassName      string                  `json:"ingressClassName,omitempty"`
	Hosts                 []string                `json:"hosts,omitempty"`
	HostsTruncated        bool                    `json:"hostsTruncated,omitempty"`
	TLSConfigured         bool                    `json:"tlsConfigured"`
	TLSHostCount          int                     `json:"tlsHostCount"`
	BackendServices       []IngressBackendSummary `json:"backendServices,omitempty"`
	LoadBalancerAllocated bool                    `json:"loadBalancerAllocated"`
}

type EndpointCountSummary struct {
	Total       int `json:"total"`
	Ready       int `json:"ready"`
	NotReady    int `json:"notReady"`
	Unknown     int `json:"unknown"`
	Serving     int `json:"serving"`
	Terminating int `json:"terminating"`
}

type EndpointPortSummary struct {
	Name        string `json:"name,omitempty"`
	Port        *int32 `json:"port,omitempty"`
	Protocol    string `json:"protocol,omitempty"`
	AppProtocol string `json:"appProtocol,omitempty"`
}

type EndpointSliceSummaryDetails struct {
	AddressType      string                `json:"addressType"`
	ServiceName      string                `json:"serviceName,omitempty"`
	EndpointsSummary EndpointCountSummary  `json:"endpointsSummary"`
	Ports            []EndpointPortSummary `json:"ports,omitempty"`
	TargetRefs       []ResourceLink        `json:"targetRefs,omitempty"`
	TargetsTruncated bool                  `json:"targetsTruncated,omitempty"`
	NodeNames        []string              `json:"nodeNames,omitempty"`
}

type SelectorSummary struct {
	MatchesAll           bool `json:"matchesAll"`
	MatchLabelCount      int  `json:"matchLabelCount"`
	MatchExpressionCount int  `json:"matchExpressionCount"`
}

type NetworkPolicyPeerSummary struct {
	PodSelectorCount       int `json:"podSelectorCount"`
	NamespaceSelectorCount int `json:"namespaceSelectorCount"`
	IPBlockCount           int `json:"ipBlockCount"`
	PortCount              int `json:"portCount"`
}

type NetworkPolicySummaryDetails struct {
	PolicyTypes        []string                  `json:"policyTypes,omitempty"`
	PodSelector        SelectorSummary           `json:"podSelector"`
	IngressRuleCount   int                       `json:"ingressRuleCount"`
	EgressRuleCount    int                       `json:"egressRuleCount"`
	IngressPeerSummary *NetworkPolicyPeerSummary `json:"ingressPeerSummary,omitempty"`
	EgressPeerSummary  *NetworkPolicyPeerSummary `json:"egressPeerSummary,omitempty"`
}

type PVCSummaryDetails struct {
	Phase            string   `json:"phase"`
	AccessModes      []string `json:"accessModes,omitempty"`
	RequestedStorage string   `json:"requestedStorage,omitempty"`
	CapacityStorage  string   `json:"capacityStorage,omitempty"`
	VolumeMode       string   `json:"volumeMode,omitempty"`
	StorageClassName string   `json:"storageClassName,omitempty"`
	VolumeName       string   `json:"volumeName,omitempty"`
}

type PVSummaryDetails struct {
	Phase            string        `json:"phase"`
	CapacityStorage  string        `json:"capacityStorage,omitempty"`
	AccessModes      []string      `json:"accessModes,omitempty"`
	ReclaimPolicy    string        `json:"reclaimPolicy,omitempty"`
	VolumeMode       string        `json:"volumeMode,omitempty"`
	StorageClassName string        `json:"storageClassName,omitempty"`
	ClaimRef         *ResourceLink `json:"claimRef,omitempty"`
}

type StorageClassSummaryDetails struct {
	Provisioner          string `json:"provisioner"`
	ReclaimPolicy        string `json:"reclaimPolicy,omitempty"`
	VolumeBindingMode    string `json:"volumeBindingMode,omitempty"`
	AllowVolumeExpansion *bool  `json:"allowVolumeExpansion,omitempty"`
	IsDefault            bool   `json:"isDefault"`
}

type NodeSummaryDetails struct {
	ReadyState              string              `json:"readyState"` // "true", "false", or "unknown"
	Cordoned                bool                `json:"cordoned"`
	Roles                   []string            `json:"roles,omitempty"`
	KubeletVersion          string              `json:"kubeletVersion,omitempty"`
	Architecture            string              `json:"architecture,omitempty"`
	OperatingSystem         string              `json:"operatingSystem,omitempty"`
	ContainerRuntimeVersion string              `json:"containerRuntimeVersion,omitempty"`
	Allocatable             *ResourceQuantities `json:"allocatable,omitempty"`
	Conditions              []SafeCondition     `json:"conditions,omitempty"`
	TaintCount              int                 `json:"taintCount"`
}

type NamespaceSummaryDetails struct {
	Phase string `json:"phase"`
}

// ExplainPayload is the safe Explain Why export.
type ExplainPayload struct {
	SchemaVersion string     `json:"schemaVersion"`
	ReportID      string     `json:"reportId"`
	ClusterID     string     `json:"clusterId"`
	SessionEpoch  string     `json:"sessionEpoch"`
	Subject       SubjectRef `json:"subject"`
	CollectedAt   time.Time  `json:"collectedAt"`
	Coverage      Coverage   `json:"coverage"`
	// RootCause is "identified", "unknown" or "no_rule_matched". It is never
	// a health verdict.
	RootCause string    `json:"rootCause"`
	Findings  []Finding `json:"findings"`
	Issues    []Issue   `json:"issues,omitempty"`
}

type SubjectRef struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	UID       string `json:"uid"`
}

type Coverage struct {
	State     string           `json:"state"`
	Freshness string           `json:"freshness"`
	Scopes    []string         `json:"scopes,omitempty"`
	Missing   []string         `json:"missing,omitempty"`
	Withheld  []string         `json:"withheld,omitempty"`
	Sources   []SourceCoverage `json:"sources,omitempty"`
}

// SourceCoverage is the availability and provenance of one evidence source.
type SourceCoverage struct {
	Source       string     `json:"source"`
	Availability string     `json:"availability"`
	ObservedAt   *time.Time `json:"observedAt,omitempty"`
}

type Finding struct {
	RuleID          string   `json:"ruleId"`
	Severity        string   `json:"severity"`
	ConfidenceClass string   `json:"confidenceClass"`
	Facts           []Fact   `json:"facts,omitempty"`
	EvidenceRefs    []string `json:"evidenceRefs,omitempty"`
	NextSteps       []string `json:"nextSteps,omitempty"`
	// Redacted is set when a fact value failed validation and was replaced.
	Redacted bool `json:"redacted,omitempty"`
	// FreeTextOmitted is set when the desktop holds prose for this finding
	// that is not exported.
	FreeTextOmitted bool `json:"freeTextOmitted,omitempty"`
}

// Fact is one structured observation; Value is untrusted cluster data.
type Fact struct {
	Code  string `json:"code"`
	Value string `json:"value"`
}

type Issue struct {
	Scope string `json:"scope"`
	Code  string `json:"code"`
}

// ListResourcesResult is one page of summaries.
type ListResourcesResult struct {
	SchemaVersion string            `json:"schemaVersion"`
	Items         []ResourceSummary `json:"items"`
	NextCursor    string            `json:"nextCursor,omitempty"`
	Truncated     bool              `json:"truncated"`
	// Coverage describes this page's list collection: complete when every item
	// on the page was read without a bounded failure; partial when some reads
	// failed. It does not mean the full inventory was listed.
	Coverage string `json:"coverage"`
	// CollectionComplete is true only when Truncated is false and no further
	// pages remain for this list query (including overflow-buffered items).
	CollectionComplete bool `json:"collectionComplete"`
}
