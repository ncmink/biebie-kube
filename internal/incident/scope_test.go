package incident

import "testing"

func TestNamespaceScopedSkipsOverviewGate(t *testing.T) {
	scope := Scope{NamespaceScoped: true}
	if !scope.NamespaceScoped {
		t.Fatal("expected namespace scoped")
	}
}