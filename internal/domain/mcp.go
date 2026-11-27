package domain

import "time"

// McpSchemaVersion is the export contract version for MCP tool payloads.
const McpSchemaVersion = "1"

// McpTool lists Phase-1 tools.
type McpTool string

const (
	McpToolListSharedClusters McpTool = "list_shared_clusters"
	McpToolListResources      McpTool = "list_resources"
	McpToolGetResourceSummary McpTool = "get_resource_summary"
	McpToolExplainResource    McpTool = "explain_resource"
)

// McpCapability grants optional behaviour.
type McpCapability string

const (
	McpCapClusterScopedInventory McpCapability = "cluster_scoped_inventory"
	McpCapAllNamespaces          McpCapability = "all_namespaces"
)

// McpGrantInput is the consent payload from the UI.
type McpGrantInput struct {
	ClientLabel       string                    `json:"clientLabel"`
	ClientPreset      McpClientPreset           `json:"clientPreset,omitempty"`
	ClusterID         string                    `json:"clusterId"`
	Namespaces        []string                  `json:"namespaces"`
	AllNamespaces     bool                      `json:"allNamespaces,omitempty"`
	Tools             []McpTool                 `json:"tools"`
	Capabilities      []McpCapability           `json:"capabilities,omitempty"`
	Permissions       []McpResourcePermissionID `json:"permissions"`
	AccessMode        McpAccessMode             `json:"accessMode,omitempty"`
	LifetimeMin       int                       `json:"lifetimeMin,omitempty"`
	ProductionAck     bool                      `json:"productionAck,omitempty"`
	DataSharingAck    bool                      `json:"dataSharingAck,omitempty"`
}

// McpGrant describes one active grant for the UI.
type McpGrant struct {
	ID                 string                    `json:"id"`
	ContractVersion    string                    `json:"contractVersion"`
	ClientLabel        string                    `json:"clientLabel"`
	ClientPreset       McpClientPreset           `json:"clientPreset,omitempty"`
	ClusterID          string                    `json:"clusterId"`
	ClusterName        string                    `json:"clusterName"`
	Environment        string                    `json:"environment,omitempty"`
	SessionEpoch       string                    `json:"sessionEpoch"`
	Namespaces         []string                  `json:"namespaces"`
	AllNamespaces      bool                      `json:"allNamespaces,omitempty"`
	Tools              []McpTool                 `json:"tools"`
	Capabilities       []McpCapability           `json:"capabilities,omitempty"`
	Permissions        []McpResourcePermissionID `json:"permissions"`
	AccessMode         McpAccessMode             `json:"accessMode"`
	CreatedAt          time.Time                 `json:"createdAt"`
	ExpiresAt          time.Time                 `json:"expiresAt"`
	LastAccessAt       *time.Time                `json:"lastAccessAt,omitempty"`
	ProductionAck      bool                      `json:"productionAck"`
	RemainingLifetimeS int64                     `json:"remainingLifetimeS,omitempty"`
}