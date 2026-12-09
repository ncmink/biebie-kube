package domain

import "time"

// Health is the traffic light a row shows. It is derived from a resource's
// own status, never from HTTP success.
type Health string

// Health values.
const (
	HealthUnknown  Health = "unknown"
	HealthHealthy  Health = "healthy"
	HealthWarning  Health = "warning"
	HealthCritical Health = "critical"
	HealthProgress Health = "progressing"
)

// Kind identifies a Kubernetes resource type in the navigation tree.
//
// The catalogue is data rather than a switch statement, so adding a built-in
// kind — and later a custom resource — does not mean touching the list, detail
// and YAML paths separately.
type Kind string

// Built-in kinds covered by the MVP navigation.
const (
	KindPod                     Kind = "pods"
	KindDeployment              Kind = "deployments"
	KindStatefulSet             Kind = "statefulsets"
	KindDaemonSet               Kind = "daemonsets"
	KindJob                     Kind = "jobs"
	KindCronJob                 Kind = "cronjobs"
	KindReplicaSet              Kind = "replicasets"
	KindReplicationController   Kind = "replicationcontrollers"
	KindConfigMap               Kind = "configmaps"
	KindSecret                  Kind = "secrets"
	KindResourceQuota           Kind = "resourcequotas"
	KindLimitRange              Kind = "limitranges"
	KindHorizontalPodAutoscaler Kind = "horizontalpodautoscalers"
	KindPodDisruptionBudget     Kind = "poddisruptionbudgets"
	KindPriorityClass           Kind = "priorityclasses"
	KindRuntimeClass            Kind = "runtimeclasses"
	KindLease                   Kind = "leases"
	KindMutatingWebhook         Kind = "mutatingwebhookconfigurations"
	KindValidatingWebhook       Kind = "validatingwebhookconfigurations"
	KindService                 Kind = "services"
	KindEndpointSlice           Kind = "endpointslices"
	KindEndpoints               Kind = "endpoints"
	KindIngress                 Kind = "ingresses"
	KindIngressClass            Kind = "ingressclasses"
	KindNetworkPolicy           Kind = "networkpolicies"
	KindPersistentVolume        Kind = "persistentvolumes"
	KindPersistentVolumeClaim   Kind = "persistentvolumeclaims"
	KindStorageClass            Kind = "storageclasses"
	KindServiceAccount          Kind = "serviceaccounts"
	KindRole                    Kind = "roles"
	KindRoleBinding             Kind = "rolebindings"
	KindClusterRole             Kind = "clusterroles"
	KindClusterRoleBinding      Kind = "clusterrolebindings"
	KindNamespace               Kind = "namespaces"
	KindNode                    Kind = "nodes"
	KindEvent                   Kind = "events"

	KindCustomResourceDefinition Kind = "customresourcedefinitions"
)

// CustomKind names a custom resource type.
//
// Plural and group together are what makes it unique — two operators may both
// define "policies" — and the result cannot collide with a built-in kind,
// which is a bare plural with no dot in it.
func CustomKind(plural, group string) Kind { return Kind(plural + "." + group) }

// Category groups kinds in the sidebar.
type Category string

// Sidebar groups.
const (
	CategoryWorkloads Category = "Workloads"
	CategoryConfig    Category = "Config"
	CategoryNetwork   Category = "Network"
	CategoryStorage   Category = "Storage"
	CategoryAccess    Category = "Access Control"
	CategoryCluster   Category = "Cluster"

	// CategoryCustom holds what the cluster's own operators installed. Its
	// entries are discovered per cluster instead of being compiled in, so it
	// is grouped a second time by API group in the sidebar — a cluster with
	// twenty definitions across five groups is a list nobody can scan flat.
	CategoryCustom Category = "Custom Resources"
)

// KindInfo describes one entry in the resource catalogue.
type KindInfo struct {
	Kind     Kind     `json:"kind"`
	Title    string   `json:"title"`
	Category Category `json:"category"`

	Group    string `json:"group"`
	Version  string `json:"version"`
	Resource string `json:"resource"`

	Namespaced bool `json:"namespaced"`

	// Columns are the kind-specific column keys, in display order. Name,
	// namespace and age are implicit and rendered by the table itself.
	Columns []Column `json:"columns"`

	// Sensitive marks kinds whose values must stay masked until the user asks
	// for them explicitly.
	Sensitive bool `json:"sensitive"`

	// Standalone sits outside a collapsible group, the way Nodes, Namespaces
	// and Events do in the sidebar.
	Standalone bool `json:"standalone,omitempty"`

	// Custom marks an entry that came from a CustomResourceDefinition in the
	// cluster rather than from the compiled-in catalogue. Its columns are the
	// definition's own, so two clusters can show the same kind differently.
	Custom bool `json:"custom,omitempty"`

	// MetadataSource records whether navigation metadata came from the
	// compiled-in catalogue, CRD enrichment or discovery alone.
	MetadataSource MetadataSource `json:"metadataSource,omitempty"`

	// Unverified marks a built-in kind shown without successful API discovery.
	Unverified bool `json:"unverified,omitempty"`

	// Verbs are the API verbs discovery reported for this type. Object-level
	// RBAC may still deny them individually.
	Verbs []string `json:"verbs,omitempty"`

	// Actions are the changes this kind accepts beyond editing its manifest.
	//
	// They are declared here so the menu the user right-clicks and the code
	// that carries the request out read the same list and cannot come to
	// disagree about what is on offer. Custom resources have none: what an
	// operator's resource means is not something this application can know.
	Actions []ResourceAction `json:"actions,omitempty"`
}

// Column describes one kind-specific table column.
type Column struct {
	Key   string `json:"key"`
	Title string `json:"title"`

	// Mono renders the value in the monospace face, for numbers and IPs.
	Mono bool `json:"mono,omitempty"`

	// Path is the JSONPath a custom resource's value is read from, copied from
	// the definition's own printer columns. Built-in kinds leave it empty and
	// are rendered by compiled-in code instead.
	//
	// It stays on this side of the binding: the frontend receives the value
	// already resolved in ResourceRow.Fields and has no expression to evaluate.
	Path string `json:"-"`
}

// ResourceRef addresses one object.
type ResourceRef struct {
	Kind      Kind   `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

// ResourceRow is one line of a resource table.
//
// Kind-specific values live in Fields rather than in a per-kind struct, so a
// single virtualized table renders every kind — including custom resources,
// whose columns are not known at compile time.
type ResourceRow struct {
	// Key is the object's identity within its kind: "namespace/name", or the
	// bare name for a cluster-scoped kind. Rows are ordered and patched by it
	// rather than by UID, because a UID changes when an object is recreated
	// under the same name and the table would lose the row the user is on.
	Key string `json:"key"`

	UID       string `json:"uid"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`

	Health Health `json:"health"`
	Status string `json:"status,omitempty"`

	CreatedAt time.Time `json:"createdAt"`

	Fields map[string]string `json:"fields,omitempty"`
}

// Sort keys the table understands beyond a kind's own column keys. Anything
// else is read from a row's Fields, so a custom resource sorts by its own
// printer columns without a compiled-in case for it.
const (
	SortKeyCreated   = "createdAt"
	SortKeyName      = "name"
	SortKeyNamespace = "namespace"
	SortKeyStatus    = "status"
)

// QueryMode selects how a table filter is interpreted.
type QueryMode string

const (
	// QueryModeText matches a case-insensitive name substring.
	QueryModeText QueryMode = "text"
	// QueryModeExpression evaluates a typed filter expression.
	QueryModeExpression QueryMode = "expression"
)

// ListQuery is what a table asks for: which slice of which order.
//
// Filtering, sorting and windowing all happen where the whole truth is, which
// is here rather than in the renderer. A filter applied to a window would only
// ever search what happened to be sent, and would report a resource that
// exists as missing.
type ListQuery struct {
	Namespace string `json:"namespace"`

	// Mode selects text or expression filtering. Empty means text.
	Mode QueryMode `json:"mode,omitempty"`

	// Filter matches a name fragment, case-insensitively, in text mode.
	Filter string `json:"filter,omitempty"`

	// Expression is a typed filter in expression mode.
	Expression string `json:"expression,omitempty"`

	// LabelSelector and FieldSelector narrow server scope when applied.
	LabelSelector string `json:"labelSelector,omitempty"`
	FieldSelector string `json:"fieldSelector,omitempty"`

	// SortKey is empty for the default order, which is newest first: an
	// engineer opening a list is almost always looking for what just changed.
	SortKey  string `json:"sortKey,omitempty"`
	SortDesc bool   `json:"sortDesc,omitempty"`

	Offset int `json:"offset,omitempty"`
	Limit  int `json:"limit,omitempty"`

	// Token identifies the table the frontend is building, and comes back on
	// every patch computed for it. A patch is described in terms of the window
	// its query produced, so one still in flight when the filter changes would
	// otherwise be applied to a table it does not describe.
	Token string `json:"token,omitempty"`
}

// QueryDiagnostic reports whether a query compiled.
type QueryDiagnostic struct {
	Valid    bool   `json:"valid"`
	Error    string `json:"error,omitempty"`
	Position int    `json:"position,omitempty"`
}

// Window bounds for one table request. The frontend renders a window of rows
// and appends as the user scrolls, so a page is large enough to scroll through
// without a round trip and small enough to cross the binding in one piece.
const (
	DefaultListLimit = 500
	MaxListLimit     = 2000
)

// Normalise fills in the defaults and clamps the window, so every caller gets
// the same order and no caller can ask for a page too large to send.
func (q ListQuery) Normalise() ListQuery {
	if q.SortKey == "" {
		q.SortKey = SortKeyCreated
		q.SortDesc = true
	}
	if q.Limit <= 0 {
		q.Limit = DefaultListLimit
	}
	if q.Limit > MaxListLimit {
		q.Limit = MaxListLimit
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return q
}

// ResourcePage is a rendered table: the rows plus the columns they fill.
type ResourcePage struct {
	Kind    Kind          `json:"kind"`
	Columns []Column      `json:"columns"`
	Rows    []ResourceRow `json:"rows"`

	// Namespaced tells the UI whether to show the namespace column.
	Namespaced bool `json:"namespaced"`

	// Total is how many objects of this kind the view holds before the filter,
	// Matched how many the filter left, and Rows the window starting at
	// Offset. Reporting all three is what lets the table say "40 of 12000"
	// instead of quietly showing a prefix and calling it the list.
	Total   int `json:"total"`
	Matched int `json:"matched"`
	Offset  int `json:"offset"`

	// Loaded is how many rows the cache holds for this scope. While Loading is
	// true it may be below the server total.
	Loaded int `json:"loaded,omitempty"`

	// Unknown is how many rows were excluded because a typed predicate saw an
	// unknown value rather than a definite false.
	Unknown int `json:"unknown,omitempty"`

	// Loading marks a page served from a first API request while the watch is
	// still filling its cache. The counts are a floor, not the truth, and the
	// watch will correct them within moments.
	Loading bool `json:"loading,omitempty"`

	// Access reports whether the view is live, snapshot-only or forbidden.
	Access ListAccess `json:"access,omitempty"`

	// ObservedAt is when a snapshot-only view was last read from the API.
	ObservedAt *time.Time `json:"observedAt,omitempty"`
}

// ContainerInfo describes one container of a pod, for the container selector
// used by logs and the terminal.
type ContainerInfo struct {
	Name  string `json:"name"`
	Image string `json:"image"`

	Ready        bool   `json:"ready"`
	State        string `json:"state"`
	RestartCount int32  `json:"restartCount"`

	// LastTerminationReason and LastExitCode describe the current terminated
	// state when present, otherwise the previous container instance. They
	// preserve termination evidence both before and after a restart.
	LastTerminationReason string `json:"lastTerminationReason,omitempty"`
	LastExitCode          int32  `json:"lastExitCode,omitempty"`

	// Init marks init containers, whose logs are read differently.
	Init bool `json:"init"`

	// The fields below are the container card on the pod detail page. They are
	// optional because the log and terminal selectors reuse this type and only
	// need a name.
	Ports   []ContainerPort `json:"ports,omitempty"`
	Env     []EnvVar        `json:"env,omitempty"`
	EnvFrom []string        `json:"envFrom,omitempty"`
	Mounts  []VolumeMount   `json:"mounts,omitempty"`
	Command []string        `json:"command,omitempty"`
	Args    []string        `json:"args,omitempty"`

	Liveness  *ContainerProbe `json:"liveness,omitempty"`
	Readiness *ContainerProbe `json:"readiness,omitempty"`
	Startup   *ContainerProbe `json:"startup,omitempty"`

	Requests map[string]string `json:"requests,omitempty"`
	Limits   map[string]string `json:"limits,omitempty"`

	StartedAt      *time.Time `json:"startedAt,omitempty"`
	LastStartedAt  *time.Time `json:"lastStartedAt,omitempty"`
	LastFinishedAt *time.Time `json:"lastFinishedAt,omitempty"`
}

// PodDetail is the scrolling detail page of a pod.
type PodDetail struct {
	Ref ResourceRef `json:"ref"`

	CreatedAt time.Time `json:"createdAt"`

	Status   string   `json:"status"`
	Health   Health   `json:"health"`
	Node     string   `json:"node"`
	PodIP    string   `json:"podIp"`
	PodIPs   []string `json:"podIps,omitempty"`
	HostIP   string   `json:"hostIp"`
	QOSClass string   `json:"qosClass"`

	ServiceAccount string `json:"serviceAccount,omitempty"`

	// ControlledBy is the controller owner, such as "ReplicaSet grafana-abc".
	ControlledBy string `json:"controlledBy,omitempty"`

	StartedAt *time.Time `json:"startedAt,omitempty"`

	Containers     []ContainerInfo `json:"containers"`
	InitContainers []ContainerInfo `json:"initContainers"`

	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`

	Volumes     []PodVolume `json:"volumes,omitempty"`
	Conditions  []Condition `json:"conditions,omitempty"`
	Tolerations []string    `json:"tolerations,omitempty"`

	// Ports are the container ports, offered as port-forward suggestions.
	Ports []ContainerPort `json:"ports,omitempty"`
}

// Condition is a status condition, shown on detail pages.
type Condition struct {
	Type    string     `json:"type"`
	Status  string     `json:"status"`
	Reason  string     `json:"reason,omitempty"`
	Message string     `json:"message,omitempty"`
	Since   *time.Time `json:"since,omitempty"`
}

// ContainerPort is a port a container declares.
type ContainerPort struct {
	Name     string `json:"name,omitempty"`
	Port     int32  `json:"port"`
	Protocol string `json:"protocol"`
}

// PodVolume is one volume the pod mounts, named the way an inspector lists it.
type PodVolume struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// EnvVar is one environment entry. From describes valueFrom when Value is empty,
// for example "secret/grafana:admin-password" or "field metadata.name".
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
	From  string `json:"from,omitempty"`
}

// VolumeMount is where a pod volume appears inside a container.
type VolumeMount struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	ReadOnly bool   `json:"readOnly,omitempty"`
	SubPath  string `json:"subPath,omitempty"`
}

// ContainerProbe is a liveness, readiness or startup probe.
//
// Kind is http-get, tcp-socket, exec or grpc. Target is the address or command
// the probe hits, such as "http://:3000/api/health".
type ContainerProbe struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`

	InitialDelay     int32 `json:"initialDelay,omitempty"`
	Timeout          int32 `json:"timeout,omitempty"`
	Period           int32 `json:"period,omitempty"`
	SuccessThreshold int32 `json:"successThreshold,omitempty"`
	FailureThreshold int32 `json:"failureThreshold,omitempty"`
}

// EventRow is one line of the event viewer.
type EventRow struct {
	UID string `json:"uid"`

	Type    string `json:"type"`
	Reason  string `json:"reason"`
	Object  string `json:"object"`
	Message string `json:"message"`

	Namespace string `json:"namespace,omitempty"`
	Count     int32  `json:"count"`

	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
}

// ClusterOverview is the cluster dashboard.
//
// Every count is optional in practice: a cluster where the engineer may only
// read one namespace still renders, with the parts it cannot see left unset.
type ClusterOverview struct {
	ClusterID string `json:"clusterId"`

	ServerVersion string `json:"serverVersion,omitempty"`
	Platform      string `json:"platform,omitempty"`

	Nodes      Counter `json:"nodes"`
	Pods       Counter `json:"pods"`
	Namespaces int     `json:"namespaces"`

	Deployments  int `json:"deployments"`
	StatefulSets int `json:"statefulSets"`
	DaemonSets   int `json:"daemonSets"`

	// Metrics are absent when the cluster has no metrics-server. That is a
	// normal state, not an error.
	Metrics *ClusterMetrics `json:"metrics,omitempty"`

	// NodeCapacity is per-node allocatable, requests, limits and usage.
	// Absent when the account cannot list nodes.
	NodeCapacity []NodeCapacity `json:"nodeCapacity,omitempty"`

	// UnscheduledPods counts Pending pods with no node assigned yet.
	UnscheduledPods int `json:"unscheduledPods,omitempty"`

	// UnscheduledGPUPods counts Pending unscheduled pods that request a GPU.
	UnscheduledGPUPods int `json:"unscheduledGpuPods,omitempty"`

	RecentWarnings []EventRow `json:"recentWarnings,omitempty"`
}

// Counter is a ready/total pair.
type Counter struct {
	Ready int `json:"ready"`
	Total int `json:"total"`
}

// ClusterMetrics is aggregate usage, present only when metrics-server answers.
type ClusterMetrics struct {
	CPUUsedMilli        int64 `json:"cpuUsedMilli"`
	CPUCapacityMilli    int64 `json:"cpuCapacityMilli"`
	CPUAllocatableMilli int64 `json:"cpuAllocatableMilli"`

	MemoryUsedBytes        int64 `json:"memoryUsedBytes"`
	MemoryCapacityBytes    int64 `json:"memoryCapacityBytes"`
	MemoryAllocatableBytes int64 `json:"memoryAllocatableBytes"`
}

// NodeCapacity is one node's allocatable resources, what pods have reserved,
// and what metrics-server reports as in use.
type NodeCapacity struct {
	Name string `json:"name"`

	Ready    bool `json:"ready"`
	Cordoned bool `json:"cordoned"`

	CPUAllocatableMilli    int64 `json:"cpuAllocatableMilli"`
	MemoryAllocatableBytes int64 `json:"memoryAllocatableBytes"`
	MaxPods                int   `json:"maxPods"`

	CPURequestMilli    int64 `json:"cpuRequestMilli"`
	MemoryRequestBytes int64 `json:"memoryRequestBytes"`

	CPULimitMilli    int64 `json:"cpuLimitMilli"`
	MemoryLimitBytes int64 `json:"memoryLimitBytes"`

	CPUUsedMilli    int64 `json:"cpuUsedMilli,omitempty"`
	MemoryUsedBytes int64 `json:"memoryUsedBytes,omitempty"`
	PodsUsed        int   `json:"podsUsed"`

	GPU []GPUResource `json:"gpu,omitempty"`
}

// GPUResource is one extended accelerator resource on a node.
type GPUResource struct {
	Name        string `json:"name"`
	Allocatable int64  `json:"allocatable"`
	Requested   int64  `json:"requested"`
}

// NodeDetail is the typed view Explain Why reads for one node.
//
// It is not a Wails payload. The inspector still uses ResourceInspect; this
// shape exists so incident rules can quote conditions without re-parsing YAML.
type NodeDetail struct {
	Name     string
	Ready    bool
	Cordoned bool
	MaxPods  int

	Conditions []Condition
}

// NodePods is a bounded summary of the pods assigned to one node.
type NodePods struct {
	PodsUsed int
	MaxPods  int

	// ByPhase counts every pod the list returned, including finished ones.
	// PodsUsed is the scheduler's count and is smaller.
	ByPhase map[string]int

	Stuck  []NodeStuckPod
	Agents []NodeAgentPod
}

// NodeStuckPod is a pod that has a node but still has no sandbox or containers.
type NodeStuckPod struct {
	Namespace string
	Name      string
	Phase     string
	Reason    string
}

// NodeAgentPod is a kube-system DaemonSet pod on the node that is not ready.
//
// The name is whatever the cluster called it. Nothing here decides which
// network plugin that name belongs to.
type NodeAgentPod struct {
	Namespace string
	Name      string
	Phase     string

	Containers     []NodeAgentContainer
	InitContainers []NodeAgentContainer
}

// NodeAgentContainer is one container of a not-ready kube-system DaemonSet pod.
//
// LastTerminationMessage is kept because a network agent's init container
// often says why it died only on the previous termination, while the current
// state is just CrashLoopBackOff.
type NodeAgentContainer struct {
	Name                   string
	Init                   bool
	State                  string
	LastTerminationReason  string
	LastTerminationMessage string
}

// SearchHit is one result of the global resource search.
type SearchHit struct {
	Kind      Kind   `json:"kind"`
	KindTitle string `json:"kindTitle"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	Health    Health `json:"health"`
}

// KindPresence is how many objects of a kind exist in the current namespace
// (or cluster-wide for cluster-scoped kinds). Zero means the sidebar should
// fade that entry.
type KindPresence struct {
	Kind  Kind `json:"kind"`
	Count int  `json:"count"`
}

// DataEntry is one key from a ConfigMap or Secret `data` (or `binaryData`) map.
//
// Value is exactly what Kubernetes stores on the object: plaintext for
// ConfigMap `data`, and base64 for Secret `data` and ConfigMap `binaryData`.
// Inspect never decodes it. Revealing a secret in the UI decodes that stored
// encoding; until then the drawer shows base64.
type DataEntry struct {
	Key   string `json:"key"`
	Value string `json:"value"`

	// Binary marks ConfigMap binaryData (and is unused for Secrets, whose
	// data is always base64 in the API JSON).
	Binary bool `json:"binary,omitempty"`
}

// ResourceInspect is the right-hand inspector for one object.
type ResourceInspect struct {
	Ref       ResourceRef `json:"ref"`
	CreatedAt time.Time   `json:"createdAt"`

	// Type is a Secret's type (Opaque, kubernetes.io/tls, …).
	Type string `json:"type,omitempty"`

	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`

	// Properties are kind-specific inspector rows (selector, replica counts, …).
	Properties []InspectProperty `json:"properties,omitempty"`

	Data []DataEntry `json:"data,omitempty"`
}

// InspectProperty is one extra row in the right-hand inspector.
type InspectProperty struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Mono  bool   `json:"mono,omitempty"`
}
