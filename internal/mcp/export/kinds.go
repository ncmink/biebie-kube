package export

import "biebie-kube/internal/domain"

// AllowedKind reports whether a kind may appear in MCP list/summary tools.
func AllowedKind(kind domain.Kind, clusterScoped bool) bool {
	switch kind {
	case domain.KindPod, domain.KindDeployment, domain.KindStatefulSet,
		domain.KindDaemonSet, domain.KindReplicaSet, domain.KindJob, domain.KindCronJob,
		domain.KindService, domain.KindPersistentVolumeClaim:
		return true
	case domain.KindNode:
		return clusterScoped
	default:
		return false
	}
}

// AllListKinds returns builtin kinds safe for default namespace grants.
func AllListKinds() []domain.Kind {
	return []domain.Kind{
		domain.KindPod, domain.KindDeployment, domain.KindStatefulSet,
		domain.KindDaemonSet, domain.KindReplicaSet, domain.KindJob, domain.KindCronJob,
		domain.KindService, domain.KindPersistentVolumeClaim,
	}
}