package grant

import (
	"time"

	"biebie-kube/internal/domain"
)

// Record is one in-memory MCP grant.
type Record struct {
	ID              string
	ContractVersion string
	Token           []byte
	ClientLabel     string
	ClientPreset    domain.McpClientPreset
	ClusterID       string
	SessionEpoch    string
	Namespaces      map[string]struct{}
	AllNamespaces   bool
	Tools           map[domain.McpTool]struct{}
	Capabilities    map[domain.McpCapability]struct{}
	Permissions     map[domain.McpResourcePermissionID]struct{}
	AccessMode      domain.McpAccessMode
	CreatedAt       time.Time
	ExpiresAt       time.Time
	LastAccessAt    time.Time
	ProductionAck   bool
	Revoked         bool
	Cursors         *Cursors
}

func (r Record) AllowsTool(tool domain.McpTool) bool {
	_, ok := r.Tools[tool]
	return ok
}

func (r Record) HasPermission(id domain.McpResourcePermissionID) bool {
	_, ok := r.Permissions[id]
	return ok
}

func (r Record) NamespaceAllowed(ns string) bool {
	if r.AllNamespaces {
		return ns != ""
	}
	if len(r.Namespaces) == 0 {
		return false
	}
	_, ok := r.Namespaces[ns]
	return ok
}

// ClusterScoped reads opt-in for cluster-scoped inventory.
func (r Record) ClusterScopedReads() bool {
	_, ok := r.Capabilities[domain.McpCapClusterScopedInventory]
	return ok
}

// ClusterScoped is kept for callers that used the Phase-1 name.
func (r Record) ClusterScoped() bool { return r.ClusterScopedReads() }

func (r Record) Alive(now time.Time) bool {
	if r.Revoked {
		return false
	}
	return now.Before(r.ExpiresAt)
}