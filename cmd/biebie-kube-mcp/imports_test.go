package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The helper speaks to the desktop only. Anything that can reach a cluster
// must stay out of its binary, including through transitive imports.
func TestImportGraphExcludesClusterPackages(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "biebie-kube/cmd/biebie-kube-mcp").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	deps := strings.Fields(string(out))
	if len(deps) == 0 {
		t.Fatal("go list returned no dependencies")
	}

	// Each root forbids itself and every package beneath it.
	forbiddenTrees := []string{
		"k8s.io",
		"biebie-kube/internal/cluster",
		"biebie-kube/internal/kube",
		"biebie-kube/internal/kubeconfig",
		"biebie-kube/internal/resources",
		"biebie-kube/internal/incident",
		"biebie-kube/internal/mcp/grant",
	}
	// The dispatcher is forbidden, but its contract and bridge children are not.
	forbiddenExact := []string{"biebie-kube/internal/mcp"}

	for _, dep := range deps {
		for _, root := range forbiddenTrees {
			if dep == root || strings.HasPrefix(dep, root+"/") {
				t.Errorf("helper links forbidden package %s", dep)
			}
		}
		for _, pkg := range forbiddenExact {
			if dep == pkg {
				t.Errorf("helper links forbidden package %s", dep)
			}
		}
	}
}
