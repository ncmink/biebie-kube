package permissions

import "biebie-kube/internal/domain"

// Catalog returns permission groups for UI and validation.
func Catalog() []domain.McpPermissionGroup {
	impl := func(id domain.McpResourcePermissionID, title, group, res, gk, gt string, cluster bool, optIn string) domain.McpPermissionDefinition {
		return domain.McpPermissionDefinition{
			ID: id, Title: title, APIGroup: group, Resource: res,
			ClusterScoped: cluster, Implemented: true, GroupKey: gk, GroupTitle: gt,
			RequiresOptIn: optIn,
		}
	}
	planned := func(id domain.McpResourcePermissionID, title, group, res, gk, gt string, cluster bool, optIn string) domain.McpPermissionDefinition {
		d := impl(id, title, group, res, gk, gt, cluster, optIn)
		d.Implemented = false
		return d
	}

	workloads := []domain.McpPermissionDefinition{
		impl(domain.PermPods, "Pods", "", "pods", "workloads", "Workloads", false, ""),
		impl(domain.PermDeploy, "Deployments", "apps", "deployments", "workloads", "Workloads", false, ""),
		impl(domain.PermSTS, "StatefulSets", "apps", "statefulsets", "workloads", "Workloads", false, ""),
		impl(domain.PermDS, "DaemonSets", "apps", "daemonsets", "workloads", "Workloads", false, ""),
		impl(domain.PermRS, "ReplicaSets", "apps", "replicasets", "workloads", "Workloads", false, ""),
		impl(domain.PermJobs, "Jobs", "batch", "jobs", "workloads", "Workloads", false, ""),
		impl(domain.PermCronJobs, "CronJobs", "batch", "cronjobs", "workloads", "Workloads", false, ""),
	}
	networking := []domain.McpPermissionDefinition{
		impl(domain.PermSvc, "Services", "", "services", "networking", "Networking", false, ""),
		planned("networking.ingresses", "Ingresses", "networking.k8s.io", "ingresses", "networking", "Networking", false, ""),
		planned("networking.endpointslices", "EndpointSlices", "discovery.k8s.io", "endpointslices", "networking", "Networking", false, ""),
		planned("networking.networkpolicies", "NetworkPolicies", "networking.k8s.io", "networkpolicies", "networking", "Networking", false, ""),
	}
	config := []domain.McpPermissionDefinition{
		planned("configuration.configmaps", "ConfigMap metadata", "", "configmaps", "configuration", "Configuration", false, ""),
		planned("configuration.hpa", "HorizontalPodAutoscalers", "autoscaling", "horizontalpodautoscalers", "configuration", "Configuration", false, ""),
		planned("configuration.pdb", "PodDisruptionBudgets", "policy", "poddisruptionbudgets", "configuration", "Configuration", false, ""),
	}
	storage := []domain.McpPermissionDefinition{
		impl(domain.PermPVC, "PersistentVolumeClaims", "", "persistentvolumeclaims", "storage", "Storage", false, ""),
		planned("storage.persistentvolumes", "PersistentVolumes", "", "persistentvolumes", "storage", "Storage", true, string(domain.McpCapClusterScopedInventory)),
		planned("storage.storageclasses", "StorageClasses", "storage.k8s.io", "storageclasses", "storage", "Storage", true, string(domain.McpCapClusterScopedInventory)),
	}
	nodes := []domain.McpPermissionDefinition{
		impl(domain.PermNodes, "Nodes", "", "nodes", "nodes", "Nodes and capacity", true, string(domain.McpCapClusterScopedInventory)),
		planned("nodes.capacity", "Node capacity summaries", "", "nodes", "nodes", "Nodes and capacity", true, string(domain.McpCapClusterScopedInventory)),
	}
	other := []domain.McpPermissionDefinition{
		planned("events.warnings", "Warning events", "", "events", "events", "Events and metrics", false, ""),
		planned("metrics.pods", "Pod metrics", "metrics.k8s.io", "pods", "events", "Events and metrics", false, ""),
		planned("gitops.argocd", "Argo CD Applications", "argoproj.io", "applications", "gitops", "GitOps", false, ""),
		planned("delivery.rollouts", "Rollouts", "argoproj.io", "rollouts", "delivery", "Progressive delivery", false, ""),
		planned("gpu.devices", "DeviceClasses", "resource.k8s.io", "deviceclasses", "gpu", "GPU and devices", true, string(domain.McpCapClusterScopedInventory)),
		planned("cert.health", "Certificate health", "", "certificates", "cert", "Certificate health", false, ""),
		planned("helm.releases", "Helm releases", "", "secrets", "helm", "Helm", false, ""),
	}

	return []domain.McpPermissionGroup{
		{Key: "workloads", Title: "Workloads", Permissions: workloads},
		{Key: "networking", Title: "Networking", Permissions: networking},
		{Key: "configuration", Title: "Configuration", Permissions: config},
		{Key: "storage", Title: "Storage", Permissions: storage},
		{Key: "nodes", Title: "Nodes and capacity", Permissions: nodes},
		{Key: "other", Title: "Events, GitOps, GPU, certificates, Helm", Permissions: other},
	}
}

// ImplementedSet validates permission IDs at grant creation.
func ImplementedSet() map[domain.McpResourcePermissionID]domain.McpPermissionDefinition {
	out := make(map[domain.McpResourcePermissionID]domain.McpPermissionDefinition)
	for _, g := range Catalog() {
		for _, p := range g.Permissions {
			if p.Implemented {
				out[p.ID] = p
			}
		}
	}
	return out
}

// AllowedLifetimesMinutes are UI choices capped by security policy.
var AllowedLifetimesMinutes = []int{15, 30, 60, 480}