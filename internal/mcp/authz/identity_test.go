package authz

import (
	"errors"
	"testing"

	"biebie-kube/internal/domain"
)

func TestNormalizeResourceAcceptsApprovedAliasesOnly(t *testing.T) {
	cases := map[string]domain.Kind{
		"pods": domain.KindPod, "Pod": domain.KindPod, "pod": domain.KindPod, "po": domain.KindPod,
		"Deployment":                              domain.KindDeployment,
		"deploy":                                  domain.KindDeployment,
		"deployments.apps":                        domain.KindDeployment,
		"apps/deployments":                        domain.KindDeployment,
		"cronjobs.batch":                          domain.KindCronJob,
		"pvc":                                     domain.KindPersistentVolumeClaim,
		"Node":                                    domain.KindNode,
		"configmaps":                              domain.KindConfigMap,
		"cm":                                      domain.KindConfigMap,
		"ConfigMap":                               domain.KindConfigMap,
		"hpa":                                     domain.KindHorizontalPodAutoscaler,
		"autoscaling/horizontalpodautoscalers":    domain.KindHorizontalPodAutoscaler,
		"horizontalpodautoscalers.autoscaling":    domain.KindHorizontalPodAutoscaler,
		"pdb":                                     domain.KindPodDisruptionBudget,
		"policy/poddisruptionbudgets":             domain.KindPodDisruptionBudget,
		"ingresses":                               domain.KindIngress,
		"ing":                                     domain.KindIngress,
		"networking.k8s.io/ingresses":             domain.KindIngress,
		"endpointslices":                          domain.KindEndpointSlice,
		"discovery.k8s.io/endpointslices":         domain.KindEndpointSlice,
		"networkpolicies":                         domain.KindNetworkPolicy,
		"netpol":                                  domain.KindNetworkPolicy,
		"networking.k8s.io/networkpolicies":       domain.KindNetworkPolicy,
		"persistentvolumes":                       domain.KindPersistentVolume,
		"pv":                                      domain.KindPersistentVolume,
		"storageclasses":                          domain.KindStorageClass,
		"sc":                                      domain.KindStorageClass,
		"storage.k8s.io/storageclasses":           domain.KindStorageClass,
		"namespaces":                              domain.KindNamespace,
		"ns":                                      domain.KindNamespace,
		"Namespace":                               domain.KindNamespace,
		"events":                                  domain.KindEvent,
		"ev":                                      domain.KindEvent,
	}
	for raw, want := range cases {
		id, err := NormalizeResource(raw)
		if err != nil || id.Kind != want {
			t.Fatalf("%q => %+v %v, want %s", raw, id, err, want)
		}
	}

	for _, raw := range []string{
		"", "secrets", "Secret",
		"observability.events", "certificatesigningrequests", // evidence-only, never listable
		"applications", "argoproj.io/applications", "rollouts", "deviceclasses", // OI-05/06 unimplemented
		"pods.example.com", "deployments.example.io", "example.com/pods", "apps/pods", "/pods",
		"ingresses.extensions", "extensions/ingresses", // legacy group rejected
		"widgets.widgets.example.io", "pods\n", "PODS; drop",
	} {
		if _, err := NormalizeResource(raw); !errors.Is(err, ErrUnsupportedResource) {
			t.Fatalf("%q accepted or wrong error: %v", raw, err)
		}
	}
}

func TestAliasTableHasNoAmbiguity(t *testing.T) {
	if len(aliases.ambiguous) != 0 {
		t.Fatalf("ambiguous aliases in catalogue: %v", aliases.ambiguous)
	}
}

func TestVerifyServedIdentityRejectsShadowingCRDAndUnsupportedVersion(t *testing.T) {
	id, err := NormalizeResource("pods")
	if err != nil {
		t.Fatal(err)
	}
	shadow := func(domain.Kind) (domain.KindInfo, bool) {
		return domain.KindInfo{Kind: domain.KindPod, Group: "pods.example.com", Version: "v1", Resource: "pods", Namespaced: true}, true
	}
	if err := VerifyServedIdentity(id, shadow); !errors.Is(err, ErrAPIIdentityMismatch) {
		t.Fatalf("shadowing group accepted: %v", err)
	}
	renamed := func(domain.Kind) (domain.KindInfo, bool) {
		return domain.KindInfo{Kind: domain.KindPod, Group: "", Version: "v1", Resource: "widgets", Namespaced: true}, true
	}
	if err := VerifyServedIdentity(id, renamed); !errors.Is(err, ErrAPIIdentityMismatch) {
		t.Fatalf("renamed resource accepted: %v", err)
	}
	wrongScope := func(domain.Kind) (domain.KindInfo, bool) {
		return domain.KindInfo{Kind: domain.KindPod, Group: "", Version: "v1", Resource: "pods", Namespaced: false}, true
	}
	if err := VerifyServedIdentity(id, wrongScope); !errors.Is(err, ErrAPIIdentityMismatch) {
		t.Fatalf("wrong namespace scope accepted: %v", err)
	}

	hpaID, err := NormalizeResource("hpa")
	if err != nil {
		t.Fatal(err)
	}
	legacyV1 := func(domain.Kind) (domain.KindInfo, bool) {
		return domain.KindInfo{Kind: domain.KindHorizontalPodAutoscaler, Group: "autoscaling", Version: "v1", Resource: "horizontalpodautoscalers", Namespaced: true}, true
	}
	if err := VerifyServedIdentity(hpaID, legacyV1); !errors.Is(err, ErrUnsupportedAPIVersion) {
		t.Fatalf("autoscaling/v1 accepted or wrong error: %v", err)
	}

	ingID, err := NormalizeResource("ingresses")
	if err != nil {
		t.Fatal(err)
	}
	betaIngress := func(domain.Kind) (domain.KindInfo, bool) {
		return domain.KindInfo{Kind: domain.KindIngress, Group: "networking.k8s.io", Version: "v1beta1", Resource: "ingresses", Namespaced: true}, true
	}
	if err := VerifyServedIdentity(ingID, betaIngress); !errors.Is(err, ErrUnsupportedAPIVersion) {
		t.Fatalf("networking.k8s.io/v1beta1 accepted or wrong error: %v", err)
	}

	missing := func(domain.Kind) (domain.KindInfo, bool) { return domain.KindInfo{}, false }
	if err := VerifyServedIdentity(id, missing); !errors.Is(err, ErrAPIIdentityMismatch) {
		t.Fatalf("unserved kind accepted: %v", err)
	}
	if err := VerifyServedIdentity(id, nil); !errors.Is(err, ErrAPIIdentityMismatch) {
		t.Fatalf("nil lookup accepted: %v", err)
	}
	builtin := func(k domain.Kind) (domain.KindInfo, bool) { return domain.Lookup(k) }
	for _, kindName := range []string{
		"pods", "deployments", "statefulsets", "daemonsets", "replicasets", "jobs", "cronjobs",
		"services", "ingresses", "endpointslices", "networkpolicies",
		"configmaps", "hpa", "pdb",
		"pvc", "pv", "sc",
		"nodes", "namespaces",
	} {
		norm, err := NormalizeResource(kindName)
		if err != nil {
			t.Fatalf("NormalizeResource(%q): %v", kindName, err)
		}
		if err := VerifyServedIdentity(norm, builtin); err != nil {
			t.Fatalf("VerifyServedIdentity(%q): %v", kindName, err)
		}
	}
}

func TestResolveCrossVersionAndObjectRef(t *testing.T) {
	if _, err := ResolveCrossVersionRef("apps/v1", "Deployment"); err != nil {
		t.Fatalf("expected apps/v1 Deployment to resolve: %v", err)
	}
	if _, err := ResolveCrossVersionRef("autoscaling/v1", "HorizontalPodAutoscaler"); !errors.Is(err, ErrUnsupportedAPIVersion) {
		t.Fatalf("legacy autoscaling/v1 accepted or wrong error: %v", err)
	}
	if _, err := ResolveCrossVersionRef("", "Pod"); err == nil {
		t.Fatal("empty apiVersion must be rejected in CrossVersionRef")
	}
	if _, err := ResolveCrossVersionRef("argoproj.io/v1alpha1", "Rollout"); !errors.Is(err, ErrUnsupportedResource) {
		t.Fatalf("unimplemented CRD accepted or wrong error: %v", err)
	}
	if id, err := ResolveObjectRef("", "Pod"); err != nil || id.Kind != domain.KindPod {
		t.Fatalf("core v1 ObjectRef without apiVersion should resolve Pod, got %+v %v", id, err)
	}
	if _, err := ResolveObjectRef("", "Deployment"); err == nil {
		t.Fatal("non-core kind without apiVersion must be rejected in ObjectRef")
	}
	if _, err := ResolveObjectRef("v1", "Secret"); !errors.Is(err, ErrUnsupportedResource) {
		t.Fatalf("Secret must never resolve: %v", err)
	}
}
