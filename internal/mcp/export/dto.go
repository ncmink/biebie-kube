package export

import "time"

// ResourceSummary is a safe MCP projection of one object.
type ResourceSummary struct {
	SchemaVersion string    `json:"schemaVersion"`
	Kind          string    `json:"kind"`
	Namespace     string    `json:"namespace,omitempty"`
	Name          string    `json:"name"`
	UID           string    `json:"uid"`
	CreatedAt     time.Time `json:"createdAt"`
	Health        string    `json:"health"`
	Status        string    `json:"status,omitempty"`
	Ready         string    `json:"ready,omitempty"`
	Restarts      int64     `json:"restarts,omitempty"`
	Replicas      *Replica  `json:"replicas,omitempty"`
	Containers    []ContainerSummary `json:"containers,omitempty"`
}

type Replica struct {
	Desired   int32 `json:"desired"`
	Ready     int32 `json:"ready"`
	Available int32 `json:"available,omitempty"`
}

type ContainerSummary struct {
	Name     string `json:"name"`
	Ready    bool   `json:"ready"`
	Restarts int64  `json:"restarts"`
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
}

// ExplainPayload is the safe Explain Why export.
type ExplainPayload struct {
	SchemaVersion string           `json:"schemaVersion"`
	ReportID      string           `json:"reportId"`
	ClusterID     string           `json:"clusterId"`
	SessionEpoch  string           `json:"sessionEpoch"`
	Subject       SubjectRef       `json:"subject"`
	CollectedAt   time.Time        `json:"collectedAt"`
	Coverage      Coverage         `json:"coverage"`
	Findings      []Finding        `json:"findings"`
	Issues        []Issue          `json:"issues,omitempty"`
}

type SubjectRef struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	UID       string `json:"uid"`
}

type Coverage struct {
	State   string   `json:"state"`
	Scopes  []string `json:"scopes,omitempty"`
	Missing []string `json:"missing,omitempty"`
}

type Finding struct {
	RuleID          string   `json:"ruleId"`
	Severity        string   `json:"severity"`
	ConfidenceClass string   `json:"confidenceClass"`
	Facts           []string `json:"facts,omitempty"`
	EvidenceRefs    []string `json:"evidenceRefs,omitempty"`
	NextSteps       []string `json:"nextSteps,omitempty"`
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
	Coverage      string            `json:"coverage"`
}