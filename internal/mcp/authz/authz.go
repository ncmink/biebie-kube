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
	case domain.KindService:
		return domain.PermSvc, true
	case domain.KindPersistentVolumeClaim:
		return domain.PermPVC, true
	case domain.KindNode:
		return domain.PermNodes, true
	default:
		return "", false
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
	if !ok {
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

// AuthorizeExplain applies explain rules including node cluster scope.
func AuthorizeExplain(rec *grant.Record, kind domain.Kind) error {
	if err := AuthorizeKind(rec, kind); err != nil {
		return err
	}
	if kind == domain.KindNode && !rec.ClusterScopedReads() {
		return fmt.Errorf("node explain requires cluster-scoped inventory")
	}
	return nil
}