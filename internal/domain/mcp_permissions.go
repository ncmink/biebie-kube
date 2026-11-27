package domain

import "time"

// McpGrantContractVersion is the grant permission schema stored on each grant.
const McpGrantContractVersion = "2"

// McpAccessMode is the access posture for a grant (Phase 1: observe only).
type McpAccessMode string

const McpAccessObserve McpAccessMode = "observe"

// McpResourcePermissionID is a stable permission identifier for authorization.
type McpResourcePermissionID string

// Implemented resource permissions (Phase 1 safe export).
const (
	PermPods     McpResourcePermissionID = "workloads.pods"
	PermDeploy   McpResourcePermissionID = "workloads.deployments"
	PermSTS      McpResourcePermissionID = "workloads.statefulsets"
	PermDS       McpResourcePermissionID = "workloads.daemonsets"
	PermRS       McpResourcePermissionID = "workloads.replicasets"
	PermJobs     McpResourcePermissionID = "workloads.jobs"
	PermCronJobs McpResourcePermissionID = "workloads.cronjobs"
	PermSvc      McpResourcePermissionID = "networking.services"
	PermPVC      McpResourcePermissionID = "storage.persistentvolumeclaims"
	PermNodes    McpResourcePermissionID = "nodes.nodes"
)

// McpClientPreset suggests a display label for common AI clients.
type McpClientPreset string

const (
	McpClientCursor     McpClientPreset = "Cursor"
	McpClientClaudeCode McpClientPreset = "Claude Code"
	McpClientCodex      McpClientPreset = "Codex"
	McpClientGrok       McpClientPreset = "Grok Build"
	McpClientGemini     McpClientPreset = "Gemini"
	McpClientCustom     McpClientPreset = "Custom"
)

// McpPermissionDefinition describes one selectable permission in the UI.
type McpPermissionDefinition struct {
	ID            McpResourcePermissionID `json:"id"`
	Title         string                  `json:"title"`
	APIGroup      string                  `json:"apiGroup"`
	Resource      string                  `json:"resource"`
	ClusterScoped bool                    `json:"clusterScoped"`
	Implemented   bool                    `json:"implemented"`
	GroupKey      string                  `json:"groupKey"`
	GroupTitle    string                  `json:"groupTitle"`
	RequiresOptIn string                  `json:"requiresOptIn,omitempty"`
}

// McpPermissionGroup groups definitions for the settings UI.
type McpPermissionGroup struct {
	Key         string                    `json:"key"`
	Title       string                    `json:"title"`
	Permissions []McpPermissionDefinition `json:"permissions"`
}

// McpOverview is server status for Agent Access.
type McpOverview struct {
	Enabled         bool   `json:"enabled"`
	Transport       string `json:"transport"`
	HelperAvailable bool   `json:"helperAvailable"`
	HelperPath      string `json:"helperPath,omitempty"`
	// HelperProblem says why the helper cannot serve this desktop, when it cannot.
	HelperProblem      string   `json:"helperProblem,omitempty"`
	HelperSearched     []string `json:"helperSearched,omitempty"`
	BridgeAddress      string   `json:"bridgeAddress,omitempty"`
	ActiveGrantCount   int      `json:"activeGrantCount"`
	McpEnabledGlobally bool     `json:"mcpEnabledGlobally"`
}

// McpActivityEntry is one bounded audit row (metadata only).
type McpActivityEntry struct {
	At            time.Time `json:"at"`
	GrantID       string    `json:"grantId"`
	PublicationID string    `json:"publicationId,omitempty"`
	Transport     string    `json:"transport,omitempty"`
	ClientLabel   string    `json:"clientLabel"`
	Tool          McpTool   `json:"tool"`
	ClusterID     string    `json:"clusterId,omitempty"`
	Namespace     string    `json:"namespace,omitempty"`
	Kind          string    `json:"kind,omitempty"`
	Outcome       string    `json:"outcome"`
	DurationMs    int64     `json:"durationMs,omitempty"`
	DenialReason  string    `json:"denialReason,omitempty"`
}

// McpClientConfig is a copy-ready helper invocation (no raw token).
type McpClientConfig struct {
	GrantID    string    `json:"grantId"`
	HelperPath string    `json:"helperPath"`
	Args       []string  `json:"args"`
	CursorJSON string    `json:"cursorJson"`
	ExpiresAt  time.Time `json:"expiresAt"`
}
