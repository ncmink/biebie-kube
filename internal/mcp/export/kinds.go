package export

import "biebie-kube/internal/domain"

// AllowedKind reports whether a kind may appear in MCP list/summary tools.
// Note that KindNamespace additionally enforces explicit namespace-isolation
// rules in the MCP dispatcher (cluster_scoped_inventory alone never authorizes
// all namespaces).
func AllowedKind(kind domain.Kind, clusterScoped bool) bool {
	switch kind {
	case domain.KindPod, domain.KindDeployment, domain.KindStatefulSet,
		domain.KindDaemonSet, domain.KindReplicaSet, domain.KindJob, domain.KindCronJob,
		domain.KindConfigMap, domain.KindHorizontalPodAutoscaler, domain.KindPodDisruptionBudget,
		domain.KindService, domain.KindIngress, domain.KindEndpointSlice, domain.KindNetworkPolicy,
		domain.KindPersistentVolumeClaim, domain.KindNamespace, domain.KindEvent:
		return true
	case domain.KindNode, domain.KindPersistentVolume, domain.KindStorageClass:
		return clusterScoped
	default:
		return false
	}
}

// AllListKinds returns builtin kinds safe for default namespace grants (when granted).
func AllListKinds() []domain.Kind {
	return []domain.Kind{
		domain.KindPod, domain.KindDeployment, domain.KindStatefulSet,
		domain.KindDaemonSet, domain.KindReplicaSet, domain.KindJob, domain.KindCronJob,
		domain.KindConfigMap, domain.KindHorizontalPodAutoscaler, domain.KindPodDisruptionBudget,
		domain.KindService, domain.KindIngress, domain.KindEndpointSlice, domain.KindNetworkPolicy,
		domain.KindPersistentVolumeClaim, domain.KindNamespace, domain.KindEvent,
	}
}
