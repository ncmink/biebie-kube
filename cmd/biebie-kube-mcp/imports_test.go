package main

import (
	"go/build"
	"strings"
	"testing"
)

func TestImportGraphExcludesClusterPackages(t *testing.T) {
	pkg, err := build.Import("biebie-kube/cmd/biebie-kube-mcp", "", build.FindOnly)
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{
		"k8s.io/client-go",
		"biebie-kube/internal/cluster",
		"biebie-kube/internal/kubeconfig",
	}
	for _, imp := range pkg.Imports {
		for _, bad := range forbidden {
			if imp == bad || strings.HasPrefix(imp, bad+"/") {
				t.Fatalf("forbidden import %s", imp)
			}
		}
	}
}