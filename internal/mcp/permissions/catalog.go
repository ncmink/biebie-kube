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
	evidence := func(id domain.McpResourcePermissionID, title, group, res, gk, gt string, cluster bool, optIn string) domain.McpPermissionDefinition {
		d := impl(id, title, group, res, gk, gt, cluster, optIn)
		d.EvidenceOnly = true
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
		impl(domain.PermIngresses, "Ingresses", "networking.k8s.io", "ingresses", "networking", "Networking", false, ""),
		impl(domain.PermEndpointSlices, "EndpointSlices", "discovery.k8s.io", "endpointslices", "networking", "Networking", false, ""),
		impl(domain.PermNetworkPolicies, "NetworkPolicies", "networking.k8s.io", "networkpolicies", "networking", "Networking", false, ""),
	}
	config := []domain.McpPermissionDefinition{
		impl(domain.PermConfigMaps, "ConfigMap metadata", "", "configmaps", "configuration", "Configuration", false, ""),
		impl(domain.PermHPA, "HorizontalPodAutoscalers", "autoscaling", "horizontalpodautoscalers", "configuration", "Configuration", false, ""),
		impl(domain.PermPDB, "PodDisruptionBudgets", "policy", "poddisruptionbudgets", "configuration", "Configuration", false, ""),
	}
	storage := []domain.McpPermissionDefinition{
		impl(domain.PermPVC, "PersistentVolumeClaims", "", "persistentvolumeclaims", "storage", "Storage", false, ""),
		impl(domain.PermPersistentVolumes, "PersistentVolumes", "", "persistentvolumes", "storage", "Storage", true, string(domain.McpCapClusterScopedInventory)),
		impl(domain.PermStorageClasses, "StorageClasses", "storage.k8s.io", "storageclasses", "storage", "Storage", true, string(domain.McpCapClusterScopedInventory)),
	}
	nodes := []domain.McpPermissionDefinition{
		impl(domain.PermNodes, "Nodes", "", "nodes", "nodes", "Cluster infrastructure", true, string(domain.McpCapClusterScopedInventory)),
		impl(domain.PermNamespaces, "Namespace metadata", "", "namespaces", "nodes", "Cluster infrastructure", false, ""),
		impl(domain.PermNodeCapacity, "Node capacity & accelerator headroom", "", "nodes", "nodes", "Cluster infrastructure", true, string(domain.McpCapClusterScopedInventory)),
	}
	observability := []domain.McpPermissionDefinition{
		evidence(domain.PermEvents, "Events — Explain Why evidence only", "", "events", "observability", "Observability", false, ""),
		impl(domain.PermEventsRead, "Events — direct read (list & timeline)", "", "events", "observability", "Observability", false, ""),
		impl(domain.PermMetrics, "Pod CPU & memory metrics (metrics.k8s.io)", "metrics.k8s.io", "pods", "observability", "Observability", false, ""),
	}
	gitops := []domain.McpPermissionDefinition{
		impl(domain.PermGitOpsArgoCD, "Argo CD status & resource ownership", "argoproj.io", "applications", "gitops", "GitOps", false, ""),
		impl(domain.PermGitOpsDrift, "GitOps drift vs cached repository mirror", "argoproj.io", "applications", "gitops", "GitOps", false, ""),
	}
	delivery := []domain.McpPermissionDefinition{
		planned("delivery.rollouts", "Rollouts", "argoproj.io", "rollouts", "delivery", "Progressive Delivery", false, ""),
	}
	devices := []domain.McpPermissionDefinition{
		planned("gpu.devices", "DeviceClasses", "resource.k8s.io", "deviceclasses", "gpu", "Device Intelligence", true, string(domain.McpCapClusterScopedInventory)),
	}
	cert := []domain.McpPermissionDefinition{
		evidence(domain.PermCertHealth, "Certificate health (Explain Why evidence)", "certificates.k8s.io", "certificatesigningrequests", "cert", "Certificate Health", true, string(domain.McpCapClusterScopedInventory)),
		impl(domain.PermCertHealthRead, "Certificate health report (cluster-wide metadata)", "certificates.k8s.io", "certificatesigningrequests", "cert", "Certificate Health", true, string(domain.McpCapClusterScopedInventory)),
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