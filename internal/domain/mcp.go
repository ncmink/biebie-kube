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
	McpToolExplainResource     McpTool = "explain_resource"
	McpToolGetRelatedResources McpTool = "get_related_resources"
	McpToolGetResourceEvents   McpTool = "get_resource_events"
	McpToolGetResourceMetrics  McpTool = "get_resource_metrics"
	McpToolGetClusterSummary   McpTool = "get_cluster_summary"
	McpToolGetNodeCapacity     McpTool = "get_node_capacity"
	McpToolGetCertificateHealth McpTool = "get_certificate_health"
	McpToolGetGitopsStatus      McpTool = "get_gitops_status"
	McpToolGetGitopsDrift       McpTool = "get_gitops_drift"
	// McpToolGetGrantCapabilities is self-introspection of the caller's own
	// grant. It is allowed for every live grant and reads no cluster data.
	McpToolGetGrantCapabilities McpTool = "get_grant_capabilities"
)

// McpCapability grants optional behaviour.
type McpCapability string

const (
	McpCapClusterScopedInventory McpCapability = "cluster_scoped_inventory"
	McpCapAllNamespaces          McpCapability = "all_namespaces"
)

// McpCredentialMode declares which transport credentials are issued at grant creation.
type McpCredentialMode string

const (
	// McpCredentialModeLocal issues a local stdio bridge credential (default when omitted).
	McpCredentialModeLocal McpCredentialMode = "local"
	// McpCredentialModeRemote creates the authorization grant without any local bridge credential.
	McpCredentialModeRemote McpCredentialMode = "remote"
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
	CredentialMode    McpCredentialMode         `json:"credentialMode,omitempty"`
	IssueLocalToken   *bool                     `json:"issueLocalToken,omitempty"`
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
	HasLocalCredential bool                      `json:"hasLocalCredential"`
	CreatedAt          time.Time                 `json:"createdAt"`
	ExpiresAt          time.Time                 `json:"expiresAt"`
	LastAccessAt       *time.Time                `json:"lastAccessAt,omitempty"`
	ProductionAck      bool                      `json:"productionAck"`
	RemainingLifetimeS int64                     `json:"remainingLifetimeS,omitempty"`
}