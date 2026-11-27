package grant

import (
	"sync"
	"time"

	"biebie-kube/internal/domain"
)

const auditCapacity = 256

// AuditEntry is one bounded audit record (metadata only).
type AuditEntry struct {
	At            time.Time
	GrantID       string
	PublicationID string
	Transport     string
	ClientLabel   string
	Tool          domain.McpTool
	ClusterID    string
	Namespace    string
	Kind         string
	Outcome      string
	DurationMs   int64
	DenialReason string
}

// Audit is a fixed-size in-memory ring.
type Audit struct {
	mu   sync.Mutex
	ring []AuditEntry
	idx  int
	full bool
}

// NewAudit creates an audit ring.
func NewAudit() *Audit {
	return &Audit{ring: make([]AuditEntry, auditCapacity)}
}

// RecordEvent appends one entry.
func (a *Audit) RecordEvent(e AuditEntry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ring[a.idx] = e
	a.idx++
	if a.idx >= len(a.ring) {
		a.idx = 0
		a.full = true
	}
}

// Record is the legacy shorthand.
func (a *Audit) Record(grantID, clusterID string, tool domain.McpTool, result string) {
	a.RecordEvent(AuditEntry{
		At:        time.Now().UTC(),
		GrantID:   grantID,
		Tool:      tool,
		ClusterID: clusterID,
		Outcome:   result,
	})
}

// Snapshot returns recent entries oldest-first.
func (a *Audit) Snapshot() []AuditEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.full && a.idx == 0 {
		return nil
	}
	out := make([]AuditEntry, 0, len(a.ring))
	if a.full {
		out = append(out, a.ring[a.idx:]...)
		out = append(out, a.ring[:a.idx]...)
	} else {
		out = append(out, a.ring[:a.idx]...)
	}
	return out
}