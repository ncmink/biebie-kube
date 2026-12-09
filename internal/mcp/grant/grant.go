package grant

import (
	"sync/atomic"
	"time"

	"biebie-kube/internal/domain"
)

// Record is one in-memory MCP authorization grant.
//
// Authorization scope lives on Record; local stdio credential material (Token)
// is populated only when local transport access was explicitly issued.
type Record struct {
	ID                 string
	ContractVersion    string
	HasLocalCredential bool
	Token              []byte
	ClientLabel        string
	ClientPreset       domain.McpClientPreset
	ClusterID          string
	SessionEpoch       string
	Namespaces         map[string]struct{}
	AllNamespaces      bool
	Tools              map[domain.McpTool]struct{}
	Capabilities       map[domain.McpCapability]struct{}
	Permissions        map[domain.McpResourcePermissionID]struct{}
	AccessMode         domain.McpAccessMode
	CreatedAt          time.Time
	ExpiresAt          time.Time
	LastAccessAt       time.Time
	lastAccessUnixNano atomic.Int64
	ProductionAck      bool
	Revoked            bool
	Cursors            *Cursors
}

func (r *Record) touchLastAccess(t time.Time) {
	r.lastAccessUnixNano.Store(t.UTC().UnixNano())
}

func (r *Record) lastAccessTime() time.Time {
	if ns := r.lastAccessUnixNano.Load(); ns > 0 {
		return time.Unix(0, ns).UTC()
	}
	return r.LastAccessAt
}

// cloneWithoutSecrets returns a copy of Record suitable for transport-agnostic
// authorization and dispatch without exposing local bridge secret bytes.
func (r *Record) cloneWithoutSecrets() *Record {
	out := &Record{
		ID:                 r.ID,
		ContractVersion:    r.ContractVersion,
		HasLocalCredential: r.HasLocalCredential,
		Token:              nil, // never carry local secret bytes to remote or generic callers
		ClientLabel:        r.ClientLabel,
		ClientPreset:       r.ClientPreset,
		ClusterID:          r.ClusterID,
		SessionEpoch:       r.SessionEpoch,
		Namespaces:         cloneSet(r.Namespaces),
		AllNamespaces:      r.AllNamespaces,
		Tools:              cloneSet(r.Tools),
		Capabilities:       cloneSet(r.Capabilities),
		Permissions:        cloneSet(r.Permissions),
		AccessMode:         r.AccessMode,
		CreatedAt:          r.CreatedAt,
		ExpiresAt:          r.ExpiresAt,
		LastAccessAt:       r.lastAccessTime(),
		ProductionAck:      r.ProductionAck,
		Revoked:            r.Revoked,
		Cursors:            r.Cursors,
	}
	if ns := r.lastAccessUnixNano.Load(); ns > 0 {
		out.lastAccessUnixNano.Store(ns)
	}
	return out
}

func cloneSet[K comparable](in map[K]struct{}) map[K]struct{} {
	if in == nil {
		return nil
	}
	out := make(map[K]struct{}, len(in))
	for k := range in {
		out[k] = struct{}{}
	}
	return out
}

func (r *Record) AllowsTool(tool domain.McpTool) bool {
	_, ok := r.Tools[tool]
	return ok
}

func (r *Record) HasPermission(id domain.McpResourcePermissionID) bool {
	_, ok := r.Permissions[id]
	return ok
}

func (r *Record) NamespaceAllowed(ns string) bool {
	if r.AllNamespaces {
		return ns != ""
	}
	if len(r.Namespaces) == 0 {
		return false
	}
	_, ok := r.Namespaces[ns]
	return ok
}

// ClusterScopedReads reports opt-in for cluster-scoped inventory.
func (r *Record) ClusterScopedReads() bool {
	_, ok := r.Capabilities[domain.McpCapClusterScopedInventory]
	return ok
}

// ClusterScoped is kept for callers that used the Phase-1 name.
func (r *Record) ClusterScoped() bool { return r.ClusterScopedReads() }

func (r *Record) Alive(now time.Time) bool {
	if r.Revoked {
		return false
	}
	return now.Before(r.ExpiresAt)
}
