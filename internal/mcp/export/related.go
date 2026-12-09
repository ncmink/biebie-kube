package export

import (
	"strings"
	"time"
)

const relatedMaxItems = 200

// RelatedResourcesResult is the get_related_resources payload.
type RelatedResourcesResult struct {
	SchemaVersion string              `json:"schemaVersion"`
	ClusterID     string              `json:"clusterId"`
	Subject       SubjectRef          `json:"subject"`
	Groups        []RelatedExportGroup `json:"groups"`
	Coverage      CoverageEnvelope    `json:"coverage"`
	ObservedAt    time.Time           `json:"observedAt"`
}

type RelatedExportGroup struct {
	Kind          string             `json:"kind"`
	Title         string             `json:"title"`
	Evidence      string             `json:"evidence"`
	Relationship  string             `json:"relationship,omitempty"`
	Items         []ResourceSummary  `json:"items"`
	Truncated     bool               `json:"truncated,omitempty"`
	Namespaced    bool               `json:"namespaced,omitempty"`
}

// RelatedEvidence maps internal group titles to relationship evidence classes.
func RelatedEvidence(title string) string {
	switch strings.TrimSpace(title) {
	case "Controlled By":
		return "controller_ownership"
	case "Deploy Revisions":
		return "controller_ownership"
	case "Jobs":
		return "controller_ownership"
	case "Pods":
		return "selector_or_controller"
	default:
		if title != "" {
			return "inferred"
		}
		return "unknown"
	}
}