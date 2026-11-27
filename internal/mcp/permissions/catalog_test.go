package permissions

import (
	"strings"
	"testing"
)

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
	found := make(map[string]bool)
	for _, g := range grantable {
		for _, p := range g.Permissions {
			found[string(p.ID)] = true
		}
	}
	for _, id := range []string{"workloads.pods", "networking.services", "storage.persistentvolumeclaims", "nodes.nodes"} {
		if !found[id] {
			t.Fatalf("expected grantable permission %q", id)
		}
	}
	if found["networking.ingresses"] {
		t.Fatal("ingresses must not appear in grantable catalog")
	}
}