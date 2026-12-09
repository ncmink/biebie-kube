package authz

import (
	"fmt"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/permissions"
)

// PermissionForKind maps a domain Kind to a grant permission ID.
func PermissionForKind(kind domain.Kind) (domain.McpResourcePermissionID, bool) {
	switch kind {
	case domain.KindPod:
		return domain.PermPods, true
	case domain.KindDeployment:
		return domain.PermDeploy, true
	case domain.KindStatefulSet:
		return domain.PermSTS, true
	case domain.KindDaemonSet:
		return domain.PermDS, true
	case domain.KindReplicaSet:
		return domain.PermRS, true
	case domain.KindJob:
		return domain.PermJobs, true
	case domain.KindCronJob:
		return domain.PermCronJobs, true
	case domain.KindConfigMap:
		return domain.PermConfigMaps, true
	case domain.KindHorizontalPodAutoscaler:
		return domain.PermHPA, true
	case domain.KindPodDisruptionBudget:
		return domain.PermPDB, true
	case domain.KindService:
		return domain.PermSvc, true
	case domain.KindIngress:
		return domain.PermIngresses, true
	case domain.KindEndpointSlice:
		return domain.PermEndpointSlices, true
	case domain.KindNetworkPolicy:
		return domain.PermNetworkPolicies, true
	case domain.KindPersistentVolumeClaim:
		return domain.PermPVC, true
	case domain.KindPersistentVolume:
		return domain.PermPersistentVolumes, true
	case domain.KindStorageClass:
		return domain.PermStorageClasses, true
	case domain.KindNode:
		return domain.PermNodes, true
	case domain.KindNamespace:
		return domain.PermNamespaces, true
	case domain.KindEvent:
		return domain.PermEventsRead, true
	default:
		return "", false
	}
}

// AuthorizeEventsRead gates list_resources(kind=events) and get_resource_events.
// Evidence-only observability.events never satisfies this check.
func AuthorizeEventsRead(rec *grant.Record) error {
	if rec.ContractVersion != domain.McpGrantContractVersion {
		return fmt.Errorf("grant contract %q is no longer valid; create a new grant", rec.ContractVersion)
	}
	if !rec.HasPermission(domain.PermEventsRead) {
		return fmt.Errorf("direct event read permission %q not granted", domain.PermEventsRead)
	}
	def, ok := permissions.ImplementedSet()[domain.PermEventsRead]
	if !ok || def.EvidenceOnly {
		return fmt.Errorf("permission %q is not implemented", domain.PermEventsRead)
	}
	return nil
}

// AuthorizeNodeCapacity gates get_node_capacity cluster-wide accounting.
func AuthorizeNodeCapacity(rec *grant.Record) error {
	if rec.ContractVersion != domain.McpGrantContractVersion {
		return fmt.Errorf("grant contract %q is no longer valid; create a new grant", rec.ContractVersion)
	}
	for _, id := range []domain.McpResourcePermissionID{
		domain.PermNodeCapacity, domain.PermNodes,
	} {
		if !rec.HasPermission(id) {
			return fmt.Errorf("resource permission %q not granted", id)
		}
		def, ok := permissions.ImplementedSet()[id]
		if !ok || def.EvidenceOnly {
			return fmt.Errorf("permission %q is not implemented", id)
		}
	}
	if !rec.ClusterScopedReads() {
		return fmt.Errorf("cluster-scoped reads not granted")
	}
	return nil
}

// AuthorizeGitOpsStatus gates get_gitops_status.
func AuthorizeGitOpsStatus(rec *grant.Record) error {
	if rec.ContractVersion != domain.McpGrantContractVersion {
		return fmt.Errorf("grant contract %q is no longer valid; create a new grant", rec.ContractVersion)
	}
	if !rec.HasPermission(domain.PermGitOpsArgoCD) {
		return fmt.Errorf("gitops status permission %q not granted", domain.PermGitOpsArgoCD)
	}
	def, ok := permissions.ImplementedSet()[domain.PermGitOpsArgoCD]
	if !ok || def.EvidenceOnly {
		return fmt.Errorf("permission %q is not implemented", domain.PermGitOpsArgoCD)
	}
	return nil
}

// AuthorizeGitOpsDrift gates get_gitops_drift.
func AuthorizeGitOpsDrift(rec *grant.Record) error {
	if rec.ContractVersion != domain.McpGrantContractVersion {
		return fmt.Errorf("grant contract %q is no longer valid; create a new grant", rec.ContractVersion)
	}
	if !rec.HasPermission(domain.PermGitOpsDrift) {
		return fmt.Errorf("gitops drift permission %q not granted", domain.PermGitOpsDrift)
	}
	def, ok := permissions.ImplementedSet()[domain.PermGitOpsDrift]
	if !ok || def.EvidenceOnly {
		return fmt.Errorf("permission %q is not implemented", domain.PermGitOpsDrift)
	}
	return nil
}

// AuthorizeGitOpsDriftSubject refuses drift on kinds that cannot be compared safely.
func AuthorizeGitOpsDriftSubject(kind domain.Kind) error {
	switch kind {
	case domain.KindSecret, domain.KindConfigMap:
		return fmt.Errorf("drift comparison is not available for %q", kind)
	default:
		return nil
	}
}

// AuthorizeCertHealthRead gates get_certificate_health. Evidence-only
// cert.health never satisfies this check.
func AuthorizeCertHealthRead(rec *grant.Record) error {
	if rec.ContractVersion != domain.McpGrantContractVersion {
		return fmt.Errorf("grant contract %q is no longer valid; create a new grant", rec.ContractVersion)
	}
	if !rec.HasPermission(domain.PermCertHealthRead) {
		return fmt.Errorf("certificate health report permission %q not granted", domain.PermCertHealthRead)
	}
	def, ok := permissions.ImplementedSet()[domain.PermCertHealthRead]
	if !ok || def.EvidenceOnly {
		return fmt.Errorf("permission %q is not implemented", domain.PermCertHealthRead)
	}
	if !rec.ClusterScopedReads() {
		return fmt.Errorf("cluster-scoped reads not granted")
	}
	return nil
}

// AuthorizeMetrics gates get_resource_metrics.
func AuthorizeMetrics(rec *grant.Record) error {
	if rec.ContractVersion != domain.McpGrantContractVersion {
		return fmt.Errorf("grant contract %q is no longer valid; create a new grant", rec.ContractVersion)
	}
	if !rec.HasPermission(domain.PermMetrics) {
		return fmt.Errorf("metrics permission %q not granted", domain.PermMetrics)
	}
	def, ok := permissions.ImplementedSet()[domain.PermMetrics]
	if !ok || def.EvidenceOnly {
		return fmt.Errorf("permission %q is not implemented", domain.PermMetrics)
	}
	return nil
}

// IsClusterScopedInventoryKind reports whether kind is a cluster-wide
// infrastructure resource that rejects a namespace parameter and requires
// cluster_scoped_inventory. KindNamespace is intentionally excluded because
// Namespace access follows explicit namespace-isolation rules.
func IsClusterScopedInventoryKind(kind domain.Kind) bool {
	switch kind {
	case domain.KindNode, domain.KindPersistentVolume, domain.KindStorageClass:
		return true
	default:
		return false
	}
}

// AuthorizeKind checks grant v2 permissions (default deny).
func AuthorizeKind(rec *grant.Record, kind domain.Kind) error {
	if rec.ContractVersion != domain.McpGrantContractVersion {
		return fmt.Errorf("grant contract %q is no longer valid; create a new grant", rec.ContractVersion)
	}
	if len(rec.Permissions) == 0 {
		return fmt.Errorf("grant has no resource permissions")
	}
	permID, ok := PermissionForKind(kind)
	if !ok {
		return fmt.Errorf("resource type %q is not available through MCP", kind)
	}
	if !rec.HasPermission(permID) {
		return fmt.Errorf("resource permission %q not granted", permID)
	}
	def, ok := permissions.ImplementedSet()[permID]
	if !ok || def.EvidenceOnly {
		return fmt.Errorf("permission %q is not implemented", permID)
	}
	if def.ClusterScoped && !rec.ClusterScopedReads() {
		return fmt.Errorf("cluster-scoped reads not granted")
	}
	if !export.AllowedKind(kind, rec.ClusterScopedReads()) {
		return fmt.Errorf("export policy blocks %q", kind)
	}
	return nil
}

// AuthorizeExplain applies explain rules including cluster-scoped kinds.
func AuthorizeExplain(rec *grant.Record, kind domain.Kind) error {
	if err := AuthorizeKind(rec, kind); err != nil {
		return err
	}
	if IsClusterScopedInventoryKind(kind) && !rec.ClusterScopedReads() {
		return fmt.Errorf("%s explain requires cluster-scoped inventory", kind)
	}
	return nil
}
