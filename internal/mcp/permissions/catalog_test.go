package permissions

import (
	"strings"
	"testing"

	"biebie-kube/internal/domain"
)

var listablePermissionIDs = map[domain.McpResourcePermissionID]bool{
	domain.PermPods: true, domain.PermDeploy: true, domain.PermSTS: true,
	domain.PermDS: true, domain.PermRS: true, domain.PermJobs: true, domain.PermCronJobs: true,
	domain.PermConfigMaps: true, domain.PermHPA: true, domain.PermPDB: true,
	domain.PermSvc: true, domain.PermIngresses: true, domain.PermEndpointSlices: true,
	domain.PermNetworkPolicies: true, domain.PermPVC: true, domain.PermPersistentVolumes: true,
	domain.PermStorageClasses: true, domain.PermNodes: true, domain.PermNamespaces: true,
	domain.PermEventsRead: true,
}

func TestGrantableCatalogExcludesPlanned(t *testing.T) {
	grantable := GrantableCatalog()
	for _, g := range grantable {
		for _, p := range g.Permissions {
			if !p.Implemented {
				t.Fatalf("grantable catalog includes unimplemented %q in group %q", p.ID, g.Key)
			}
			if strings.Contains(p.Title, "planned") {
				t.Fatalf("unexpected planned row %q", p.Title)
			}
		}
	}

	found := make(map[string]domain.McpPermissionDefinition)
	listableCount := 0
	evidenceCount := 0
	for _, g := range grantable {
		for _, p := range g.Permissions {
			found[string(p.ID)] = p
			if p.EvidenceOnly {
				evidenceCount++
			} else if listablePermissionIDs[p.ID] {
				listableCount++
			}
		}
	}
	if listableCount != 20 {
		t.Fatalf("expected exactly 20 implemented listable resource permissions, got %d", listableCount)
	}
	if evidenceCount != 2 {
		t.Fatalf("expected 2 evidence-only permissions, got %d", evidenceCount)
	}

	wantGrantable := []string{
		"workloads.pods", "workloads.deployments", "workloads.statefulsets",
		"workloads.daemonsets", "workloads.replicasets", "workloads.jobs", "workloads.cronjobs",
		"networking.services", "networking.ingresses", "networking.endpointslices", "networking.networkpolicies",
		"configuration.configmaps", "configuration.hpa", "configuration.pdb",
		"storage.persistentvolumeclaims", "storage.persistentvolumes", "storage.storageclasses",
		"nodes.nodes", "cluster.namespaces", "events.read",
		"observability.events", "cert.health", "cert.health.read", "observability.metrics", "nodes.capacity",
		"gitops.argocd", "gitops.drift",
	}
	for _, id := range wantGrantable {
		if _, ok := found[id]; !ok {
			t.Fatalf("expected grantable permission %q", id)
		}
	}

	// Namespace metadata authorization must remain distinct from cluster_scoped_inventory and all_namespaces.
	nsDef := found["cluster.namespaces"]
	if nsDef.ClusterScoped || nsDef.RequiresOptIn != "" {
		t.Fatalf("cluster.namespaces must not require cluster_scoped_inventory: %+v", nsDef)
	}
	for _, clusterPerm := range []string{"nodes.nodes", "storage.persistentvolumes", "storage.storageclasses", "cert.health.read"} {
		def := found[clusterPerm]
		if !def.ClusterScoped || def.RequiresOptIn != string(domain.McpCapClusterScopedInventory) {
			t.Fatalf("%s must require cluster_scoped_inventory: %+v", clusterPerm, def)
		}
	}
	for _, evPerm := range []string{"observability.events", "cert.health"} {
		if !found[evPerm].EvidenceOnly {
			t.Fatalf("%s must remain EvidenceOnly", evPerm)
		}
	}

	// Planned permissions must remain unavailable.
	for _, unimplemented := range []string{
		"delivery.rollouts", "gpu.devices",
	} {
		if _, ok := found[unimplemented]; ok {
			t.Fatalf("unimplemented permission %q must not appear in grantable catalog", unimplemented)
		}
	}
}
