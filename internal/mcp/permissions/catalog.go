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
		impl(domain.PermNodes, "Nodes", "", "nodes", "nodes", "Cluster infrastructure", true, string(domain.McpCapClusterScopedInventory)),
		planned("nodes.capacity", "Node capacity summaries", "", "nodes", "nodes", "Cluster infrastructure", true, string(domain.McpCapClusterScopedInventory)),
	}
	observability := []domain.McpPermissionDefinition{
		planned("events.warnings", "Warning events", "", "events", "observability", "Observability", false, ""),
		planned("metrics.pods", "Pod metrics", "metrics.k8s.io", "pods", "observability", "Observability", false, ""),
	}
	gitops := []domain.McpPermissionDefinition{
		planned("gitops.argocd", "Argo CD Applications", "argoproj.io", "applications", "gitops", "GitOps", false, ""),
	}
	delivery := []domain.McpPermissionDefinition{
		planned("delivery.rollouts", "Rollouts", "argoproj.io", "rollouts", "delivery", "Progressive Delivery", false, ""),
	}
	devices := []domain.McpPermissionDefinition{
		planned("gpu.devices", "DeviceClasses", "resource.k8s.io", "deviceclasses", "gpu", "Device Intelligence", true, string(domain.McpCapClusterScopedInventory)),
	}
	cert := []domain.McpPermissionDefinition{
		planned("cert.health", "Certificate health", "", "certificates", "cert", "Certificate Health", false, ""),
	}

	return []domain.McpPermissionGroup{
		{Key: "workloads", Title: "Workloads", Permissions: workloads},
		{Key: "networking", Title: "Networking", Permissions: networking},
		{Key: "configuration", Title: "Configuration", Permissions: config},
		{Key: "storage", Title: "Storage", Permissions: storage},
		{Key: "nodes", Title: "Cluster infrastructure", Permissions: nodes},
		{Key: "observability", Title: "Observability", Permissions: observability},
		{Key: "gitops", Title: "GitOps", Permissions: gitops},
		{Key: "delivery", Title: "Progressive Delivery", Permissions: delivery},
		{Key: "gpu", Title: "Device Intelligence", Permissions: devices},
		{Key: "cert", Title: "Certificate Health", Permissions: cert},
	}
}

// GrantableCatalog returns permission groups for the new-grant UI (implemented only).
func GrantableCatalog() []domain.McpPermissionGroup {
	out := make([]domain.McpPermissionGroup, 0, len(Catalog()))
	for _, g := range Catalog() {
		perms := make([]domain.McpPermissionDefinition, 0, len(g.Permissions))
		for _, p := range g.Permissions {
			if p.Implemented {
				perms = append(perms, p)
			}
		}
		if len(perms) == 0 {
			continue
		}
		out = append(out, domain.McpPermissionGroup{
			Key: g.Key, Title: g.Title, Permissions: perms,
		})
	}
	return out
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