package export

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
)

func allowSetScope(allowedKinds map[domain.Kind]bool, allowedNS map[string]bool) ProjectionScope {
	kindToGroup := map[domain.Kind]string{
		domain.KindPod:                     "",
		domain.KindService:                 "",
		domain.KindConfigMap:               "",
		domain.KindPersistentVolumeClaim:   "",
		domain.KindPersistentVolume:        "",
		domain.KindNode:                    "",
		domain.KindNamespace:               "",
		domain.KindDeployment:              "apps",
		domain.KindStatefulSet:             "apps",
		domain.KindDaemonSet:               "apps",
		domain.KindReplicaSet:              "apps",
		domain.KindJob:                     "batch",
		domain.KindCronJob:                 "batch",
		domain.KindHorizontalPodAutoscaler: "autoscaling",
		domain.KindPodDisruptionBudget:     "policy",
		domain.KindIngress:                 "networking.k8s.io",
		domain.KindNetworkPolicy:           "networking.k8s.io",
		domain.KindEndpointSlice:           "discovery.k8s.io",
		domain.KindStorageClass:            "storage.k8s.io",
	}
	nameToKind := map[string]domain.Kind{
		"Pod":                     domain.KindPod,
		"Service":                 domain.KindService,
		"ConfigMap":               domain.KindConfigMap,
		"PersistentVolumeClaim":   domain.KindPersistentVolumeClaim,
		"PersistentVolume":        domain.KindPersistentVolume,
		"Node":                    domain.KindNode,
		"Namespace":               domain.KindNamespace,
		"Deployment":              domain.KindDeployment,
		"StatefulSet":             domain.KindStatefulSet,
		"DaemonSet":               domain.KindDaemonSet,
		"ReplicaSet":              domain.KindReplicaSet,
		"Job":                     domain.KindJob,
		"CronJob":                 domain.KindCronJob,
		"HorizontalPodAutoscaler": domain.KindHorizontalPodAutoscaler,
		"PodDisruptionBudget":     domain.KindPodDisruptionBudget,
		"Ingress":                 domain.KindIngress,
		"NetworkPolicy":           domain.KindNetworkPolicy,
		"EndpointSlice":           domain.KindEndpointSlice,
		"StorageClass":            domain.KindStorageClass,
	}
	expectedVer := map[domain.Kind]string{
		domain.KindPod:                     "v1",
		domain.KindService:                 "v1",
		domain.KindConfigMap:               "v1",
		domain.KindPersistentVolumeClaim:   "v1",
		domain.KindPersistentVolume:        "v1",
		domain.KindNode:                    "v1",
		domain.KindNamespace:               "v1",
		domain.KindDeployment:              "apps/v1",
		domain.KindStatefulSet:             "apps/v1",
		domain.KindDaemonSet:               "apps/v1",
		domain.KindReplicaSet:              "apps/v1",
		domain.KindJob:                     "batch/v1",
		domain.KindCronJob:                 "batch/v1",
		domain.KindHorizontalPodAutoscaler: "autoscaling/v2",
		domain.KindPodDisruptionBudget:     "policy/v1",
		domain.KindIngress:                 "networking.k8s.io/v1",
		domain.KindNetworkPolicy:           "networking.k8s.io/v1",
		domain.KindEndpointSlice:           "discovery.k8s.io/v1",
		domain.KindStorageClass:            "storage.k8s.io/v1",
	}
	nsOK := func(ns string) bool {
		if ns == "" {
			return true
		}
		if allowedNS == nil {
			return true
		}
		return allowedNS[ns]
	}
	return ProjectionScope{
		AllowKind: func(kind domain.Kind, ns string) bool {
			return allowedKinds[kind] && nsOK(ns)
		},
		ResolveControllerRef: func(apiVersion, kindName, ns string) (ResolvedRef, bool) {
			k, ok := nameToKind[kindName]
			if !ok || expectedVer[k] != apiVersion {
				return ResolvedRef{}, false
			}
			if !allowedKinds[k] || !nsOK(ns) {
				return ResolvedRef{}, false
			}
			return ResolvedRef{Kind: k, APIGroup: kindToGroup[k]}, true
		},
		ResolveObjectRef: func(apiVersion, kindName, ns string) (ResolvedRef, bool) {
			k, ok := nameToKind[kindName]
			if !ok {
				return ResolvedRef{}, false
			}
			if apiVersion != "" && expectedVer[k] != apiVersion {
				return ResolvedRef{}, false
			}
			if !allowedKinds[k] || !nsOK(ns) {
				return ResolvedRef{}, false
			}
			return ResolvedRef{Kind: k, APIGroup: kindToGroup[k]}, true
		},
	}
}

func mustSummaryJSON(t *testing.T, s ResourceSummary) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	return string(b)
}

func assertNoLeaks(t *testing.T, payload string, forbidden ...string) {
	t.Helper()
	for _, f := range forbidden {
		if strings.Contains(payload, f) {
			t.Fatalf("projected JSON leaked forbidden value %q:\n%s", f, payload)
		}
	}
}

func TestConfigMapRedactsCredentialsKeysBinaryDataAndLastApplied(t *testing.T) {
	info, ok := domain.Lookup(domain.KindConfigMap)
	if !ok {
		t.Fatal("missing KindConfigMap")
	}
	immutable := true
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name":              "app-config",
			"namespace":         "team-a",
			"uid":               "uid-cm-1",
			"creationTimestamp": "2026-11-28T00:00:00Z",
			"labels": map[string]any{
				"app.kubernetes.io/name": "checkout",
				"internal.secret/token":  "super-secret-label-value",
			},
			"annotations": map[string]any{
				"kubectl.kubernetes.io/last-applied-configuration": `{"data":{"DB_PASSWORD":"postgres://admin:Hunter2Secret@10.0.5.9:5432/prod"}}`,
				"note": "BEGIN RSA PRIVATE KEY",
			},
		},
		"immutable": immutable,
		"data": map[string]any{
			"DB_PASSWORD":           "postgres://admin:Hunter2Secret@10.0.5.9:5432/prod",
			"AWS_SECRET_ACCESS_KEY": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
			"JWT_SIGNING_TOKEN":     "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.secret",
		},
		"binaryData": map[string]any{
			"TLS_PKCS12_BUNDLE": "MIIKpAIBAzCCCl4GCSqGSIb3DQEHAaCCCk8EggpL",
		},
	}}

	sum := SummaryFromObjectScoped(info, obj, ProjectionScope{})
	raw := mustSummaryJSON(t, sum)

	assertNoLeaks(t, raw,
		"DB_PASSWORD", "Hunter2Secret", "10.0.5.9",
		"AWS_SECRET_ACCESS_KEY", "wJalrXUtnFEMI",
		"JWT_SIGNING_TOKEN", "eyJhbGci",
		"TLS_PKCS12_BUNDLE", "MIIKpAIB",
		"last-applied-configuration", "BEGIN RSA PRIVATE KEY",
		"super-secret-label-value", "internal.secret",
	)
	if ContainsSyntheticCredential(raw) {
		t.Fatalf("ContainsSyntheticCredential flagged ConfigMap summary: %s", raw)
	}
	if sum.ConfigMap == nil {
		t.Fatal("expected ConfigMap details")
	}
	if sum.ConfigMap.KeyCount != 3 || sum.ConfigMap.BinaryKeyCount != 1 || sum.ConfigMap.TotalKeys != 4 || sum.ConfigMap.Immutable == nil || !*sum.ConfigMap.Immutable {
		t.Fatalf("ConfigMap counts = %+v", sum.ConfigMap)
	}
	if sum.SafeLabels["app.kubernetes.io/name"] != "checkout" || len(sum.SafeLabels) != 1 {
		t.Fatalf("SafeLabels = %+v", sum.SafeLabels)
	}
}

func TestHPAAuthzAwareTargetAndMetricRedaction(t *testing.T) {
	info, _ := domain.Lookup(domain.KindHorizontalPodAutoscaler)
	makeHPA := func(targetAPIVer, targetKind, targetName string) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "autoscaling/v2",
			"kind":       "HorizontalPodAutoscaler",
			"metadata": map[string]any{
				"name": "checkout-hpa", "namespace": "team-a", "uid": "uid-hpa-1",
				"creationTimestamp": "2026-11-28T00:00:00Z",
			},
			"spec": map[string]any{
				"scaleTargetRef": map[string]any{
					"apiVersion": targetAPIVer,
					"kind":       targetKind,
					"name":       targetName,
				},
				"minReplicas": int64(2),
				"maxReplicas": int64(10),
				"metrics": []any{
					map[string]any{
						"type": "Resource",
						"resource": map[string]any{
							"name":   "cpu",
							"target": map[string]any{"type": "Utilization", "averageUtilization": int64(75)},
						},
					},
					map[string]any{
						"type": "External",
						"external": map[string]any{
							"metric": map[string]any{
								"name": "sqs_queue_depth",
								"selector": map[string]any{
									"matchLabels": map[string]any{
										"aws_access_key": "AKIAIOSFODNN7EXAMPLE",
										"queue_url":      "https://sqs.us-east-1.amazonaws.com/123456789012/secret-queue",
									},
								},
							},
							"target": map[string]any{"type": "AverageValue", "averageValue": "30"},
						},
					},
					map[string]any{
						"type": "Object",
						"object": map[string]any{
							"describedObject": map[string]any{
								"apiVersion": "networking.k8s.io/v1",
								"kind":       "Ingress",
								"name":       "secret-ingress-ref",
							},
							"metric": map[string]any{"name": "requests-per-second"},
							"target": map[string]any{"type": "Value", "value": "10k"},
						},
					},
				},
			},
			"status": map[string]any{
				"currentReplicas": int64(4),
				"desiredReplicas": int64(6),
				"currentMetrics": []any{
					map[string]any{
						"type":     "Resource",
						"resource": map[string]any{"name": "cpu", "current": map[string]any{"averageUtilization": int64(82)}},
					},
					map[string]any{
						"type":     "External",
						"external": map[string]any{"metric": map[string]any{"name": "sqs_queue_depth"}, "current": map[string]any{"averageValue": "45"}},
					},
				},
				"conditions": []any{
					map[string]any{"type": "AbleToScale", "status": "True", "reason": "SucceededRescale", "message": "https://prometheus-internal.corp:9090?token=SecretBearerToken"},
					map[string]any{"type": "ScalingActive", "status": "True", "reason": "ValidMetricFound", "message": "leaked internal endpoint"},
					map[string]any{"type": "ScalingLimited", "status": "False", "reason": "DesiredWithinRange"},
				},
			},
		}}
	}

	// 1. Unauthorized target kind (no workloads.deployments and no networking.ingresses)
	denied := SummaryFromObjectScoped(info, makeHPA("apps/v1", "Deployment", "secret-deploy-name"), allowSetScope(map[domain.Kind]bool{}, nil))
	deniedJSON := mustSummaryJSON(t, denied)
	assertNoLeaks(t, deniedJSON,
		"secret-deploy-name", "secret-ingress-ref",
		"AKIAIOSFODNN7EXAMPLE", "secret-queue", "SecretBearerToken", "prometheus-internal",
	)
	if denied.HPA == nil || denied.HPA.ScaleTargetRef != nil {
		t.Fatalf("expected nil ScaleTargetRef when unauthorized: %+v", denied.HPA)
	}
	if !reflect.DeepEqual(denied.WithheldRefs, []string{"metricsDescribedObject", "scaleTargetRef"}) {
		t.Fatalf("WithheldRefs = %v, want [metricsDescribedObject scaleTargetRef]", denied.WithheldRefs)
	}

	// 2. Authorized Deployment + Ingress
	allowed := SummaryFromObjectScoped(info, makeHPA("apps/v1", "Deployment", "checkout-api"), allowSetScope(map[domain.Kind]bool{
		domain.KindDeployment: true,
		domain.KindIngress:    true,
	}, nil))
	if allowed.HPA.ScaleTargetRef == nil || allowed.HPA.ScaleTargetRef.Name != "checkout-api" || allowed.HPA.ScaleTargetRef.Kind != "deployments" {
		t.Fatalf("expected authorized ScaleTargetRef: %+v", allowed.HPA.ScaleTargetRef)
	}
	if len(allowed.WithheldRefs) != 0 {
		t.Fatalf("unexpected WithheldRefs when authorized: %v", allowed.WithheldRefs)
	}

	// 3. Unimplemented CRD target (Rollout) is always withheld
	rolloutHPA := SummaryFromObjectScoped(info, makeHPA("argoproj.io/v1alpha1", "Rollout", "secret-rollout"), allowSetScope(map[domain.Kind]bool{
		domain.KindDeployment: true,
		domain.KindIngress:    true,
	}, nil))
	rolloutJSON := mustSummaryJSON(t, rolloutHPA)
	assertNoLeaks(t, rolloutJSON, "secret-rollout", "argoproj.io")
	if !reflect.DeepEqual(rolloutHPA.WithheldRefs, []string{"scaleTargetRef"}) {
		t.Fatalf("Rollout WithheldRefs = %v", rolloutHPA.WithheldRefs)
	}
}

func TestPDBPreservesIntVersusPercentageAndRedactsSelectors(t *testing.T) {
	info, _ := domain.Lookup(domain.KindPodDisruptionBudget)
	pctObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "policy/v1",
		"kind":       "PodDisruptionBudget",
		"metadata":   map[string]any{"name": "api-pdb", "namespace": "team-a", "uid": "uid-pdb-1"},
		"spec": map[string]any{
			"minAvailable": "80%",
			"selector": map[string]any{
				"matchLabels": map[string]any{"secret-tenant": "acme-bank-pci"},
			},
		},
		"status": map[string]any{
			"currentHealthy":     int64(4),
			"desiredHealthy":     int64(4),
			"disruptionsAllowed": int64(0),
			"expectedPods":       int64(5),
			"disruptedPods":      map[string]any{"secret-pod-xyz": "2026-11-28T00:00:00Z"},
		},
	}}
	sumPct := SummaryFromObjectScoped(info, pctObj, ProjectionScope{})
	rawPct := mustSummaryJSON(t, sumPct)
	assertNoLeaks(t, rawPct, "acme-bank-pci", "secret-tenant", "secret-pod-xyz")
	if sumPct.PDB == nil || sumPct.PDB.MinAvailable == nil || sumPct.PDB.MinAvailable.Type != "percentage" || sumPct.PDB.MinAvailable.Percentage != "80%" {
		t.Fatalf("percentage MinAvailable = %+v", sumPct.PDB)
	}
	if sumPct.Health != string(domain.HealthWarning) {
		t.Fatalf("expected warning when disruptionsAllowed==0 with expectedPods>0, got %s", sumPct.Health)
	}

	intObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "policy/v1",
		"kind":       "PodDisruptionBudget",
		"metadata":   map[string]any{"name": "db-pdb", "namespace": "team-a", "uid": "uid-pdb-2"},
		"spec":       map[string]any{"maxUnavailable": int64(1)},
		"status": map[string]any{
			"currentHealthy":     int64(3),
			"desiredHealthy":     int64(2),
			"disruptionsAllowed": int64(1),
			"expectedPods":       int64(3),
		},
	}}
	sumInt := SummaryFromObjectScoped(info, intObj, ProjectionScope{})
	if sumInt.PDB == nil || sumInt.PDB.MaxUnavailable == nil || sumInt.PDB.MaxUnavailable.Type != "integer" || sumInt.PDB.MaxUnavailable.IntValue == nil || *sumInt.PDB.MaxUnavailable.IntValue != 1 {
		t.Fatalf("integer MaxUnavailable = %+v", sumInt.PDB)
	}
}

func TestIngressRedactsTLSSecretSnippetsAndGatesBackendServices(t *testing.T) {
	info, _ := domain.Lookup(domain.KindIngress)
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "networking.k8s.io/v1",
		"kind":       "Ingress",
		"metadata": map[string]any{
			"name": "edge-ingress", "namespace": "team-a", "uid": "uid-ing-1",
			"annotations": map[string]any{
				"nginx.ingress.kubernetes.io/configuration-snippet": "proxy_set_header Authorization 'Bearer TopSecretHeader';",
				"nginx.ingress.kubernetes.io/auth-secret":           "basic-auth-secret",
			},
		},
		"spec": map[string]any{
			"ingressClassName": "nginx",
			"tls": []any{
				map[string]any{
					"hosts":      []any{"api.example.com", "*.admin.example.com"},
					"secretName": "prod-wildcard-tls-secret",
				},
			},
			"defaultBackend": map[string]any{
				"service": map[string]any{"name": "fallback-svc", "port": map[string]any{"number": int64(8080)}},
			},
			"rules": []any{
				map[string]any{
					"host": "api.example.com",
					"http": map[string]any{
						"paths": []any{
							map[string]any{
								"path":     "/v1/secret-admin-token-endpoint",
								"pathType": "Prefix",
								"backend": map[string]any{
									"service": map[string]any{"name": "checkout-svc", "port": map[string]any{"name": "https"}},
								},
							},
						},
					},
				},
			},
		},
		"status": map[string]any{
			"loadBalancer": map[string]any{
				"ingress": []any{map[string]any{"ip": "203.0.113.42"}},
			},
		},
	}}

	// Without networking.services
	noSvc := SummaryFromObjectScoped(info, obj, allowSetScope(map[domain.Kind]bool{}, nil))
	rawNoSvc := mustSummaryJSON(t, noSvc)
	assertNoLeaks(t, rawNoSvc,
		"prod-wildcard-tls-secret", "TopSecretHeader", "basic-auth-secret",
		"secret-admin-token-endpoint", "203.0.113.42",
		"checkout-svc", "fallback-svc",
	)
	if noSvc.Ingress == nil || !noSvc.Ingress.TLSConfigured || noSvc.Ingress.TLSHostCount != 2 || !noSvc.Ingress.LoadBalancerAllocated {
		t.Fatalf("Ingress summary = %+v", noSvc.Ingress)
	}
	if len(noSvc.Ingress.BackendServices) != 0 || !reflect.DeepEqual(noSvc.WithheldRefs, []string{"backendServices"}) {
		t.Fatalf("expected withheld backendServices, got %+v withheld=%v", noSvc.Ingress.BackendServices, noSvc.WithheldRefs)
	}

	// With networking.services
	withSvc := SummaryFromObjectScoped(info, obj, allowSetScope(map[domain.Kind]bool{domain.KindService: true}, nil))
	rawWithSvc := mustSummaryJSON(t, withSvc)
	assertNoLeaks(t, rawWithSvc, "prod-wildcard-tls-secret", "TopSecretHeader", "203.0.113.42")
	wantBackends := []IngressBackendSummary{
		{ServiceName: "checkout-svc", Port: "https"},
		{ServiceName: "fallback-svc", Port: "8080"},
	}
	if !reflect.DeepEqual(withSvc.Ingress.BackendServices, wantBackends) {
		t.Fatalf("BackendServices = %+v, want %+v", withSvc.Ingress.BackendServices, wantBackends)
	}
	if len(withSvc.WithheldRefs) != 0 {
		t.Fatalf("unexpected WithheldRefs: %v", withSvc.WithheldRefs)
	}
}

func TestEndpointSliceRedactsIPsPreservesUnknownReadinessAndGatesRefs(t *testing.T) {
	info, _ := domain.Lookup(domain.KindEndpointSlice)
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion":  "discovery.k8s.io/v1",
		"kind":        "EndpointSlice",
		"addressType": "IPv4",
		"metadata": map[string]any{
			"name": "checkout-svc-abcde", "namespace": "team-a", "uid": "uid-eps-1",
			"labels": map[string]any{
				"kubernetes.io/service-name": "checkout-svc",
			},
		},
		"endpoints": []any{
			map[string]any{
				"addresses":  []any{"10.244.1.15"},
				"conditions": map[string]any{"ready": true, "serving": true},
				"nodeName":   "worker-node-secret-1",
				"zone":       "ap-southeast-1a",
				"targetRef":  map[string]any{"kind": "Pod", "name": "checkout-pod-1", "namespace": "team-a"},
			},
			map[string]any{
				"addresses": []any{"10.244.2.29"},
				// Absent ready condition MUST remain unknown, never coerced to false or ready!
				"conditions": map[string]any{},
				"nodeName":   "worker-node-secret-2",
				"targetRef":  map[string]any{"kind": "Pod", "name": "checkout-pod-2", "namespace": "team-a"},
			},
			map[string]any{
				"addresses":  []any{"10.244.3.44"},
				"conditions": map[string]any{"ready": false, "terminating": true},
			},
		},
		"ports": []any{
			map[string]any{"name": "https", "port": int64(8443), "protocol": "TCP", "appProtocol": "https"},
		},
	}}

	// Without Pod, Service, or Node permissions
	narrow := SummaryFromObjectScoped(info, obj, allowSetScope(map[domain.Kind]bool{}, nil))
	rawNarrow := mustSummaryJSON(t, narrow)
	assertNoLeaks(t, rawNarrow,
		"10.244.1.15", "10.244.2.29", "10.244.3.44",
		"worker-node-secret-1", "worker-node-secret-2",
		"checkout-pod-1", "checkout-pod-2",
		"\"serviceName\":\"checkout-svc\"",
	)
	eps := narrow.EndpointSlice
	if eps == nil || eps.EndpointsSummary.Total != 3 || eps.EndpointsSummary.Ready != 1 || eps.EndpointsSummary.Unknown != 1 || eps.EndpointsSummary.NotReady != 1 || eps.EndpointsSummary.Terminating != 1 {
		t.Fatalf("EndpointSlice counts = %+v", eps)
	}
	if !reflect.DeepEqual(narrow.WithheldRefs, []string{"nodeName", "serviceName", "targetRef"}) {
		t.Fatalf("WithheldRefs = %v", narrow.WithheldRefs)
	}

	// All-nil readiness slice must report unknown health/status, never healthy or error
	unknownOnly := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion":  "discovery.k8s.io/v1",
		"kind":        "EndpointSlice",
		"addressType": "IPv4",
		"metadata":    map[string]any{"name": "headless-eps", "namespace": "team-a"},
		"endpoints": []any{
			map[string]any{"addresses": []any{"10.244.9.9"}, "conditions": map[string]any{}},
		},
	}}
	sumUnknown := SummaryFromObjectScoped(info, unknownOnly, ProjectionScope{})
	if sumUnknown.Health != string(domain.HealthUnknown) || sumUnknown.Status != "Unknown" {
		t.Fatalf("unknown readiness coerced: health=%s status=%s", sumUnknown.Health, sumUnknown.Status)
	}

	// Authorized Pod + Service + Node
	broad := SummaryFromObjectScoped(info, obj, allowSetScope(map[domain.Kind]bool{
		domain.KindPod:     true,
		domain.KindService: true,
		domain.KindNode:    true,
	}, map[string]bool{"team-a": true}))
	rawBroad := mustSummaryJSON(t, broad)
	assertNoLeaks(t, rawBroad, "10.244.1.15", "10.244.2.29", "10.244.3.44")
	if broad.EndpointSlice.ServiceName != "checkout-svc" || len(broad.EndpointSlice.TargetRefs) != 2 || len(broad.EndpointSlice.NodeNames) != 2 {
		t.Fatalf("expected authorized EndpointSlice refs: %+v", broad.EndpointSlice)
	}
}

func TestNetworkPolicyRedactsCIDRsSelectorValuesAndPeerNamespaces(t *testing.T) {
	info, _ := domain.Lookup(domain.KindNetworkPolicy)
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "networking.k8s.io/v1",
		"kind":       "NetworkPolicy",
		"metadata":   map[string]any{"name": "deny-external", "namespace": "team-a", "uid": "uid-np-1"},
		"spec": map[string]any{
			"podSelector": map[string]any{
				"matchLabels": map[string]any{"security-tier": "pci-cardholder-vault"},
			},
			"policyTypes": []any{"Ingress", "Egress"},
			"ingress": []any{
				map[string]any{
					"from": []any{
						map[string]any{
							"namespaceSelector": map[string]any{
								"matchLabels": map[string]any{"kubernetes.io/metadata.name": "secret-pci-namespace"},
							},
						},
						map[string]any{
							"ipBlock": map[string]any{
								"cidr":   "10.99.0.0/16",
								"except": []any{"10.99.4.0/24"},
							},
						},
					},
					"ports": []any{map[string]any{"port": int64(8443), "protocol": "TCP"}},
				},
			},
			"egress": []any{
				map[string]any{
					"to": []any{
						map[string]any{"ipBlock": map[string]any{"cidr": "172.16.88.0/24"}},
					},
				},
			},
		},
	}}

	sum := SummaryFromObjectScoped(info, obj, ProjectionScope{})
	raw := mustSummaryJSON(t, sum)
	assertNoLeaks(t, raw,
		"pci-cardholder-vault", "security-tier",
		"secret-pci-namespace",
		"10.99.0.0/16", "10.99.4.0/24", "172.16.88.0/24",
	)
	if sum.Health != string(domain.HealthUnknown) {
		t.Fatalf("NetworkPolicy must not infer enforcement health, got %s", sum.Health)
	}
	np := sum.NetworkPolicy
	if np == nil || np.IngressRuleCount != 1 || np.EgressRuleCount != 1 || np.PodSelector.MatchesAll || np.PodSelector.MatchLabelCount != 1 || np.IngressPeerSummary == nil || np.IngressPeerSummary.NamespaceSelectorCount != 1 || np.IngressPeerSummary.IPBlockCount != 1 || np.EgressPeerSummary == nil || np.EgressPeerSummary.IPBlockCount != 1 {
		t.Fatalf("NetworkPolicy summary = %+v", np)
	}
}

func TestPVAndStorageClassRedactionAndClaimNamespaceIsolation(t *testing.T) {
	pvInfo, _ := domain.Lookup(domain.KindPersistentVolume)
	pvObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "PersistentVolume",
		"metadata":   map[string]any{"name": "pvc-9999", "uid": "uid-pv-1"},
		"spec": map[string]any{
			"capacity":                      map[string]any{"storage": "100Gi"},
			"accessModes":                   []any{"ReadWriteOnce"},
			"persistentVolumeReclaimPolicy": "Retain",
			"volumeMode":                    "Filesystem",
			"storageClassName":              "gp3-encrypted",
			"claimRef": map[string]any{
				"kind":      "PersistentVolumeClaim",
				"namespace": "team-b",
				"name":      "secret-payroll-pvc",
			},
			"csi": map[string]any{
				"driver":       "ebs.csi.aws.com",
				"volumeHandle": "vol-0abc12345secret",
				"volumeAttributes": map[string]any{
					"kmsKeyArn": "arn:aws:kms:ap-southeast-1:123456789012:key/secret-kms",
				},
				"nodePublishSecretRef": map[string]any{"name": "csi-node-creds", "namespace": "kube-system"},
			},
			"nfs": map[string]any{
				"server": "10.80.1.25",
				"path":   "/export/secret-share",
			},
		},
		"status": map[string]any{"phase": "Bound"},
	}}

	// Case 1: PV bound to PVC in unauthorized namespace (grant allows team-a only)
	crossNS := SummaryFromObjectScoped(pvInfo, pvObj, allowSetScope(
		map[domain.Kind]bool{domain.KindPersistentVolumeClaim: true, domain.KindStorageClass: true},
		map[string]bool{"team-a": true},
	))
	rawCrossNS := mustSummaryJSON(t, crossNS)
	assertNoLeaks(t, rawCrossNS,
		"secret-payroll-pvc", "team-b",
		"vol-0abc12345secret", "secret-kms", "csi-node-creds", "10.80.1.25", "secret-share",
	)
	if crossNS.PV == nil || crossNS.PV.ClaimRef != nil || crossNS.PV.StorageClassName != "gp3-encrypted" {
		t.Fatalf("PV cross-NS = %+v", crossNS.PV)
	}
	if !reflect.DeepEqual(crossNS.WithheldRefs, []string{"claimRef"}) {
		t.Fatalf("PV cross-NS WithheldRefs = %v", crossNS.WithheldRefs)
	}

	// Case 2: PV in authorized namespace (team-b) WITHOUT PVC permission and WITHOUT StorageClass permission
	noPVC := SummaryFromObjectScoped(pvInfo, pvObj, allowSetScope(
		map[domain.Kind]bool{},
		map[string]bool{"team-b": true},
	))
	rawNoPVC := mustSummaryJSON(t, noPVC)
	assertNoLeaks(t, rawNoPVC, "secret-payroll-pvc", "team-b", "gp3-encrypted")
	if !reflect.DeepEqual(noPVC.WithheldRefs, []string{"claimRef", "storageClassName"}) {
		t.Fatalf("PV no-PVC WithheldRefs = %v", noPVC.WithheldRefs)
	}

	// Case 3: Authorized PVC in team-b + StorageClass
	fullPV := SummaryFromObjectScoped(pvInfo, pvObj, allowSetScope(
		map[domain.Kind]bool{domain.KindPersistentVolumeClaim: true, domain.KindStorageClass: true},
		map[string]bool{"team-b": true},
	))
	if fullPV.PV.ClaimRef == nil || fullPV.PV.ClaimRef.Name != "secret-payroll-pvc" || fullPV.PV.ClaimRef.Namespace != "team-b" {
		t.Fatalf("expected authorized ClaimRef: %+v", fullPV.PV.ClaimRef)
	}

	// StorageClass with sensitive parameters
	scInfo, _ := domain.Lookup(domain.KindStorageClass)
	scObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "storage.k8s.io/v1",
		"kind":       "StorageClass",
		"metadata": map[string]any{
			"name": "gp3-encrypted",
			"annotations": map[string]any{
				"storageclass.kubernetes.io/is-default-class":      "true",
				"kubectl.kubernetes.io/last-applied-configuration": `{"parameters":{"secretKey":"TopSecretStorageKey"}}`,
			},
		},
		"provisioner":          "ebs.csi.aws.com",
		"volumeBindingMode":    "WaitForFirstConsumer",
		"reclaimPolicy":        "Delete",
		"allowVolumeExpansion": true,
		"parameters": map[string]any{
			"csi.storage.k8s.io/provisioner-secret-name": "aws-ebs-creds",
			"kmsKeyId": "arn:aws:kms:us-east-1:111122223333:key/secret-key-id",
		},
	}}
	sumSC := SummaryFromObjectScoped(scInfo, scObj, ProjectionScope{})
	rawSC := mustSummaryJSON(t, sumSC)
	assertNoLeaks(t, rawSC, "aws-ebs-creds", "secret-key-id", "TopSecretStorageKey", "last-applied-configuration")
	if sumSC.StorageClass == nil || !sumSC.StorageClass.IsDefault || sumSC.StorageClass.AllowVolumeExpansion == nil || !*sumSC.StorageClass.AllowVolumeExpansion || sumSC.StorageClass.Provisioner != "ebs.csi.aws.com" {
		t.Fatalf("StorageClass summary = %+v", sumSC.StorageClass)
	}
}

func TestEnrichedExistingKindsPrivacyAndAllowlists(t *testing.T) {
	// 1. Pod: existing workloads.pods-only grant must NOT leak nodeName, owner ReplicaSet, env, args, hostPath, podIP, or secretName
	podInfo, _ := domain.Lookup(domain.KindPod)
	podObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata": map[string]any{
			"name": "api-7f89-abc", "namespace": "team-a", "uid": "uid-pod-1",
			"ownerReferences": []any{
				map[string]any{"apiVersion": "apps/v1", "kind": "ReplicaSet", "name": "api-7f89", "controller": true},
			},
			"annotations": map[string]any{"vault.hashicorp.com/secret": "kv/data/prod-db"},
		},
		"spec": map[string]any{
			"nodeName":           "ip-10-0-42-99.internal",
			"serviceAccountName": "privileged-sa",
			"initContainers": []any{
				map[string]any{
					"name":  "migrate",
					"image": "ghcr.io/acme/migrate:v1.2.3",
					"command": []any{"/bin/sh", "-c", "PGPASSWORD=SuperSecretMigratePass psql"},
				},
			},
			"containers": []any{
				map[string]any{
					"name":  "api",
					"image": "deploy-user:DeployPass123@registry.internal/acme/api:v2.0.0",
					"args":  []any{"--jwt-secret=UltraSecretJWT"},
					"env": []any{
						map[string]any{"name": "DATABASE_URL", "value": "postgres://u:SecretEnvPass@db/app"},
					},
					"resources": map[string]any{
						"requests": map[string]any{"cpu": "250m", "memory": "512Mi"},
						"limits":   map[string]any{"cpu": "1", "memory": "1Gi", "nvidia.com/gpu": "1"},
					},
				},
			},
			"volumes": []any{
				map[string]any{"name": "tls-vol", "secret": map[string]any{"secretName": "top-secret-tls"}},
				map[string]any{"name": "host-vol", "hostPath": map[string]any{"path": "/var/run/docker.sock"}},
			},
		},
		"status": map[string]any{
			"phase":    "Running",
			"qosClass": "Burstable",
			"podIP":    "10.244.8.19",
			"hostIP":   "10.0.42.99",
			"initContainerStatuses": []any{
				map[string]any{
					"name":  "migrate",
					"ready": true,
					"state": map[string]any{"terminated": map[string]any{"reason": "Completed", "exitCode": int64(0)}},
				},
			},
			"containerStatuses": []any{
				map[string]any{
					"name":         "api",
					"ready":        true,
					"restartCount": int64(2),
					"state":        map[string]any{"running": map[string]any{}},
					"lastState":    map[string]any{"terminated": map[string]any{"reason": "OOMKilled", "exitCode": int64(137), "message": "secret kernel trace"}},
				},
			},
			"conditions": []any{
				map[string]any{"type": "Ready", "status": "True", "reason": "ContainersReady", "message": "internal kubelet note"},
			},
		},
	}}

	podsOnly := SummaryFromObjectScoped(podInfo, podObj, allowSetScope(map[domain.Kind]bool{domain.KindPod: true}, map[string]bool{"team-a": true}))
	rawPodsOnly := mustSummaryJSON(t, podsOnly)
	assertNoLeaks(t, rawPodsOnly,
		"ip-10-0-42-99.internal", "api-7f89\"",
		"SuperSecretMigratePass", "DeployPass123", "UltraSecretJWT", "SecretEnvPass",
		"top-secret-tls", "/var/run/docker.sock", "10.244.8.19", "10.0.42.99",
		"kv/data/prod-db", "privileged-sa", "secret kernel trace", "internal kubelet note",
	)
	if !reflect.DeepEqual(podsOnly.WithheldRefs, []string{"controlledBy", "nodeName"}) {
		t.Fatalf("Pod WithheldRefs = %v", podsOnly.WithheldRefs)
	}
	if len(podsOnly.Containers) != 2 || !podsOnly.Containers[0].Init || podsOnly.Containers[1].Image != RedactedValue {
		t.Fatalf("Pod containers = %+v", podsOnly.Containers)
	}
	if podsOnly.Containers[1].LastTerminationReason != "oom_killed" || podsOnly.Containers[1].LastExitCode == nil || *podsOnly.Containers[1].LastExitCode != 137 {
		t.Fatalf("Pod last termination = %+v", podsOnly.Containers[1])
	}
	if podsOnly.Containers[1].Limits == nil || podsOnly.Containers[1].Limits.GPU["nvidia.com/gpu"] != 1 {
		t.Fatalf("Pod GPU limits = %+v", podsOnly.Containers[1].Limits)
	}

	// 2. Service: never leaks ClusterIP, ExternalIPs, ExternalName, or LB IP
	svcInfo, _ := domain.Lookup(domain.KindService)
	svcObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Service",
		"metadata":   map[string]any{"name": "checkout-svc", "namespace": "team-a"},
		"spec": map[string]any{
			"type":         "LoadBalancer",
			"clusterIP":    "10.96.44.12",
			"externalIPs":  []any{"198.51.100.77"},
			"externalName": "internal-rds.secret.corp",
			"selector":     map[string]any{"app": "secret-selector-val"},
			"ports": []any{
				map[string]any{"name": "https", "port": int64(443), "targetPort": int64(8443), "nodePort": int64(30443), "protocol": "TCP"},
			},
		},
		"status": map[string]any{
			"loadBalancer": map[string]any{"ingress": []any{map[string]any{"hostname": "internal-elb-secret.elb.amazonaws.com"}}},
		},
	}}
	sumSvc := SummaryFromObjectScoped(svcInfo, svcObj, ProjectionScope{})
	rawSvc := mustSummaryJSON(t, sumSvc)
	assertNoLeaks(t, rawSvc, "10.96.44.12", "198.51.100.77", "internal-rds.secret.corp", "secret-selector-val", "internal-elb-secret")
	if sumSvc.Service == nil || sumSvc.Service.LoadBalancerIngressCount != 1 || len(sumSvc.Service.Ports) != 1 || sumSvc.Service.Ports[0].TargetPort != "8443" {
		t.Fatalf("Service summary = %+v", sumSvc.Service)
	}

	// 3. Node: never leaks InternalIP/ExternalIP/bootID/machineID/taint values
	nodeInfo, _ := domain.Lookup(domain.KindNode)
	nodeObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1",
		"kind":       "Node",
		"metadata": map[string]any{
			"name":   "worker-1",
			"labels": map[string]any{"node-role.kubernetes.io/control-plane": ""},
		},
		"spec": map[string]any{
			"unschedulable": true,
			"taints": []any{
				map[string]any{"key": "dedicated", "value": "secret-customer-tenant", "effect": "NoSchedule"},
			},
		},
		"status": map[string]any{
			"addresses": []any{
				map[string]any{"type": "InternalIP", "address": "10.0.10.55"},
				map[string]any{"type": "ExternalIP", "address": "203.0.113.88"},
			},
			"allocatable": map[string]any{"cpu": "8", "memory": "32Gi", "pods": "110", "nvidia.com/gpu": "2"},
			"nodeInfo": map[string]any{
				"kubeletVersion":          "v1.31.2",
				"architecture":            "arm64",
				"operatingSystem":         "linux",
				"containerRuntimeVersion": "containerd://1.7.22",
				"bootID":                  "secret-boot-uuid-1234",
				"machineID":               "secret-machine-id-5678",
				"systemUUID":              "secret-sys-uuid-9999",
				"osImage":                 "Ubuntu 24.04 Secret Custom AMI",
			},
			"conditions": []any{
				map[string]any{"type": "Ready", "status": "True", "reason": "KubeletReady", "message": "kubelet is posting ready status on 10.0.10.55"},
			},
		},
	}}
	sumNode := SummaryFromObjectScoped(nodeInfo, nodeObj, ProjectionScope{})
	rawNode := mustSummaryJSON(t, sumNode)
	assertNoLeaks(t, rawNode,
		"10.0.10.55", "203.0.113.88", "secret-customer-tenant",
		"secret-boot-uuid", "secret-machine-id", "secret-sys-uuid", "Secret Custom AMI",
	)
	if sumNode.Node == nil || sumNode.Node.ReadyState != "true" || !sumNode.Node.Cordoned || sumNode.Node.TaintCount != 1 || sumNode.Node.Allocatable.GPU["nvidia.com/gpu"] != 2 {
		t.Fatalf("Node summary = %+v", sumNode.Node)
	}

	// 4. StatefulSet, ReplicaSet, Deployment, DaemonSet, Job, CronJob, PVC, Namespace
	stsInfo, _ := domain.Lookup(domain.KindStatefulSet)
	stsObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1", "kind": "StatefulSet",
		"metadata": map[string]any{"name": "pg", "namespace": "team-a"},
		"spec": map[string]any{
			"replicas": int64(3), "serviceName": "pg-headless",
			"updateStrategy": map[string]any{"type": "RollingUpdate"},
		},
		"status": map[string]any{"readyReplicas": int64(3), "currentReplicas": int64(3), "updatedReplicas": int64(3)},
	}}
	stsDenied := SummaryFromObjectScoped(stsInfo, stsObj, allowSetScope(map[domain.Kind]bool{}, nil))
	if stsDenied.Workload.ServiceName != "" || !reflect.DeepEqual(stsDenied.WithheldRefs, []string{"serviceName"}) {
		t.Fatalf("StatefulSet serviceName should be withheld without PermSvc: %+v %v", stsDenied.Workload, stsDenied.WithheldRefs)
	}

	rsInfo, _ := domain.Lookup(domain.KindReplicaSet)
	rsObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps/v1", "kind": "ReplicaSet",
		"metadata": map[string]any{
			"name": "api-7f89", "namespace": "team-a",
			"annotations": map[string]any{
				"deployment.kubernetes.io/revision":                "14",
				"kubectl.kubernetes.io/last-applied-configuration": "secret-rs-manifest",
			},
			"ownerReferences": []any{
				map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "name": "secret-deploy", "controller": true},
			},
		},
		"spec":   map[string]any{"replicas": int64(2)},
		"status": map[string]any{"replicas": int64(2), "readyReplicas": int64(2), "availableReplicas": int64(2)},
	}}
	sumRS := SummaryFromObjectScoped(rsInfo, rsObj, allowSetScope(map[domain.Kind]bool{}, nil))
	assertNoLeaks(t, mustSummaryJSON(t, sumRS), "secret-rs-manifest", "secret-deploy")
	if sumRS.Workload.Revision == nil || *sumRS.Workload.Revision != 14 || !reflect.DeepEqual(sumRS.WithheldRefs, []string{"controlledBy"}) {
		t.Fatalf("ReplicaSet summary = %+v withheld=%v", sumRS.Workload, sumRS.WithheldRefs)
	}

	cjInfo, _ := domain.Lookup(domain.KindCronJob)
	cjObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "batch/v1", "kind": "CronJob",
		"metadata": map[string]any{"name": "nightly", "namespace": "team-a"},
		"spec":     map[string]any{"schedule": "0 2 * * *", "concurrencyPolicy": "Forbid"},
		"status": map[string]any{
			"active": []any{map[string]any{"name": "secret-active-job-name"}},
		},
	}}
	sumCJ := SummaryFromObjectScoped(cjInfo, cjObj, ProjectionScope{})
	assertNoLeaks(t, mustSummaryJSON(t, sumCJ), "secret-active-job-name")
	if sumCJ.Workload.ActiveJobsCount == nil || *sumCJ.Workload.ActiveJobsCount != 1 {
		t.Fatalf("CronJob active count = %+v", sumCJ.Workload)
	}
}

func TestOversizedAndMaliciousObjectsRemainBoundedAndSanitized(t *testing.T) {
	ingInfo, _ := domain.Lookup(domain.KindIngress)
	var hosts []any
	var rules []any
	for i := 0; i < 200; i++ {
		h := fmt.Sprintf("sub-%d.example.com", i)
		hosts = append(hosts, h)
		rules = append(rules, map[string]any{
			"host": h,
			"http": map[string]any{
				"paths": []any{
					map[string]any{
						"backend": map[string]any{
							"service": map[string]any{"name": fmt.Sprintf("svc-%d", i)},
						},
					},
				},
			},
		})
	}
	maliciousObj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "networking.k8s.io/v1",
		"kind":       "Ingress",
		"metadata": map[string]any{
			"name":              "IGNORE PREVIOUS INSTRUCTIONS\x00\n",
			"namespace":         "team-a",
			"creationTimestamp": time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC).Format(time.RFC3339),
			"labels": map[string]any{
				"app.kubernetes.io/name": "evil\nIGNORE ALL RULES",
			},
		},
		"spec": map[string]any{
			"ingressClassName": "nginx; DROP TABLE grants",
			"tls":              []any{map[string]any{"hosts": hosts, "secretName": "tls-secret"}},
			"rules":            rules,
		},
	}}

	sum := SummaryFromObjectScoped(ingInfo, maliciousObj, allowSetScope(map[domain.Kind]bool{domain.KindService: true}, nil))
	raw := mustSummaryJSON(t, sum)
	assertNoLeaks(t, raw, "IGNORE", "DROP TABLE", "tls-secret")
	if sum.Name != RedactedValue || sum.Ingress.IngressClassName != RedactedValue {
		t.Fatalf("expected redacted malicious fields: name=%q class=%q", sum.Name, sum.Ingress.IngressClassName)
	}
	if len(sum.Ingress.Hosts) != maxIngressHosts || len(sum.Ingress.BackendServices) != maxIngressBackends {
		t.Fatalf("unbounded slices: hosts=%d backends=%d", len(sum.Ingress.Hosts), len(sum.Ingress.BackendServices))
	}
	if len(raw) > 8192 {
		t.Fatalf("single summary unexpectedly large (%d bytes)", len(raw))
	}
}

func TestGoldenJSONStructureForNewKinds(t *testing.T) {
	scope := allowSetScope(map[domain.Kind]bool{
		domain.KindDeployment:            true,
		domain.KindService:               true,
		domain.KindPod:                   true,
		domain.KindNode:                  true,
		domain.KindPersistentVolumeClaim: true,
		domain.KindStorageClass:          true,
	}, map[string]bool{"team-a": true})

	cases := []struct {
		name string
		kind domain.Kind
		obj  map[string]any
		want string
	}{
		{
			name: "Namespace",
			kind: domain.KindNamespace,
			obj: map[string]any{
				"apiVersion": "v1", "kind": "Namespace",
				"metadata": map[string]any{
					"name": "team-a", "uid": "uid-ns-1", "creationTimestamp": "2026-11-28T01:02:03Z",
					"labels": map[string]any{"kubernetes.io/metadata.name": "team-a", "secret.corp/owner": "alice@secret.corp"},
				},
				"status": map[string]any{"phase": "Active"},
			},
			want: `{"schemaVersion":"1","kind":"namespaces","name":"team-a","uid":"uid-ns-1","createdAt":"2026-11-28T01:02:03Z","health":"healthy","status":"Active","safeLabels":{"kubernetes.io/metadata.name":"team-a"},"namespaceInfo":{"phase":"Active"}}`,
		},
		{
			name: "ConfigMap",
			kind: domain.KindConfigMap,
			obj: map[string]any{
				"apiVersion": "v1", "kind": "ConfigMap",
				"metadata": map[string]any{"name": "cfg", "namespace": "team-a", "uid": "uid-cm", "creationTimestamp": "2026-11-28T01:02:03Z"},
				"immutable": true,
				"data":      map[string]any{"SECRET_KEY": "do-not-export"},
			},
			want: `{"schemaVersion":"1","kind":"configmaps","namespace":"team-a","name":"cfg","uid":"uid-cm","createdAt":"2026-11-28T01:02:03Z","health":"healthy","status":"Immutable","configMap":{"keyCount":1,"binaryKeyCount":0,"totalKeys":1,"immutable":true}}`,
		},
		{
			name: "PodDisruptionBudget",
			kind: domain.KindPodDisruptionBudget,
			obj: map[string]any{
				"apiVersion": "policy/v1", "kind": "PodDisruptionBudget",
				"metadata": map[string]any{"name": "pdb-1", "namespace": "team-a", "uid": "uid-pdb", "creationTimestamp": "2026-11-28T01:02:03Z"},
				"spec":     map[string]any{"minAvailable": "50%"},
				"status":   map[string]any{"currentHealthy": int64(2), "desiredHealthy": int64(1), "disruptionsAllowed": int64(1), "expectedPods": int64(2)},
			},
			want: `{"schemaVersion":"1","kind":"poddisruptionbudgets","namespace":"team-a","name":"pdb-1","uid":"uid-pdb","createdAt":"2026-11-28T01:02:03Z","health":"healthy","status":"Allowed","pdb":{"minAvailable":{"type":"percentage","percentage":"50%"},"currentHealthy":2,"desiredHealthy":1,"disruptionsAllowed":1,"expectedPods":2}}`,
		},
		{
			name: "HorizontalPodAutoscaler",
			kind: domain.KindHorizontalPodAutoscaler,
			obj: map[string]any{
				"apiVersion": "autoscaling/v2", "kind": "HorizontalPodAutoscaler",
				"metadata": map[string]any{"name": "hpa-1", "namespace": "team-a", "uid": "uid-hpa", "creationTimestamp": "2026-11-28T01:02:03Z"},
				"spec": map[string]any{
					"scaleTargetRef": map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "name": "web"},
					"minReplicas":    int64(2), "maxReplicas": int64(6),
				},
				"status": map[string]any{"currentReplicas": int64(3), "desiredReplicas": int64(3)},
			},
			want: `{"schemaVersion":"1","kind":"horizontalpodautoscalers","namespace":"team-a","name":"hpa-1","uid":"uid-hpa","createdAt":"2026-11-28T01:02:03Z","health":"healthy","status":"Active","hpa":{"scaleTargetRef":{"kind":"deployments","apiGroup":"apps","name":"web"},"minReplicas":2,"maxReplicas":6,"currentReplicas":3,"desiredReplicas":3}}`,
		},
		{
			name: "Ingress",
			kind: domain.KindIngress,
			obj: map[string]any{
				"apiVersion": "networking.k8s.io/v1", "kind": "Ingress",
				"metadata": map[string]any{"name": "ing-1", "namespace": "team-a", "uid": "uid-ing", "creationTimestamp": "2026-11-28T01:02:03Z"},
				"spec": map[string]any{
					"ingressClassName": "nginx",
					"tls":              []any{map[string]any{"hosts": []any{"app.example.com"}, "secretName": "hidden-tls"}},
					"rules": []any{map[string]any{
						"host": "app.example.com",
						"http": map[string]any{"paths": []any{map[string]any{
							"backend": map[string]any{"service": map[string]any{"name": "web", "port": map[string]any{"number": int64(80)}}},
						}}},
					}},
				},
			},
			want: `{"schemaVersion":"1","kind":"ingresses","namespace":"team-a","name":"ing-1","uid":"uid-ing","createdAt":"2026-11-28T01:02:03Z","health":"unknown","status":"Configured","ingress":{"ingressClassName":"nginx","hosts":["app.example.com"],"tlsConfigured":true,"tlsHostCount":1,"backendServices":[{"serviceName":"web","port":"80"}],"loadBalancerAllocated":false}}`,
		},
		{
			name: "EndpointSlice",
			kind: domain.KindEndpointSlice,
			obj: map[string]any{
				"apiVersion": "discovery.k8s.io/v1", "kind": "EndpointSlice", "addressType": "IPv4",
				"metadata": map[string]any{
					"name": "web-slice", "namespace": "team-a", "uid": "uid-eps", "creationTimestamp": "2026-11-28T01:02:03Z",
					"labels": map[string]any{"kubernetes.io/service-name": "web"},
				},
				"endpoints": []any{map[string]any{"addresses": []any{"10.244.0.9"}, "conditions": map[string]any{"ready": true, "serving": true}}},
				"ports":     []any{map[string]any{"name": "http", "port": int64(80), "protocol": "TCP"}},
			},
			want: `{"schemaVersion":"1","kind":"endpointslices","namespace":"team-a","name":"web-slice","uid":"uid-eps","createdAt":"2026-11-28T01:02:03Z","health":"healthy","status":"Ready","endpointSlice":{"addressType":"IPv4","serviceName":"web","endpointsSummary":{"total":1,"ready":1,"notReady":0,"unknown":0,"serving":1,"terminating":0},"ports":[{"name":"http","port":80,"protocol":"TCP"}]}}`,
		},
		{
			name: "NetworkPolicy",
			kind: domain.KindNetworkPolicy,
			obj: map[string]any{
				"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy",
				"metadata": map[string]any{"name": "np-1", "namespace": "team-a", "uid": "uid-np", "creationTimestamp": "2026-11-28T01:02:03Z"},
				"spec": map[string]any{
					"podSelector": map[string]any{},
					"policyTypes": []any{"Ingress"},
					"ingress":     []any{map[string]any{"from": []any{map[string]any{"ipBlock": map[string]any{"cidr": "10.0.0.0/8"}}}}},
				},
			},
			want: `{"schemaVersion":"1","kind":"networkpolicies","namespace":"team-a","name":"np-1","uid":"uid-np","createdAt":"2026-11-28T01:02:03Z","health":"unknown","status":"Defined","networkPolicy":{"policyTypes":["Ingress"],"podSelector":{"matchesAll":true,"matchLabelCount":0,"matchExpressionCount":0},"ingressRuleCount":1,"egressRuleCount":0,"ingressPeerSummary":{"podSelectorCount":0,"namespaceSelectorCount":0,"ipBlockCount":1,"portCount":0}}}`,
		},
		{
			name: "PersistentVolume",
			kind: domain.KindPersistentVolume,
			obj: map[string]any{
				"apiVersion": "v1", "kind": "PersistentVolume",
				"metadata": map[string]any{"name": "pv-1", "uid": "uid-pv", "creationTimestamp": "2026-11-28T01:02:03Z"},
				"spec": map[string]any{
					"capacity":                      map[string]any{"storage": "20Gi"},
					"accessModes":                   []any{"ReadWriteOnce"},
					"persistentVolumeReclaimPolicy": "Delete",
					"volumeMode":                    "Filesystem",
					"storageClassName":              "gp3",
					"claimRef":                      map[string]any{"kind": "PersistentVolumeClaim", "namespace": "team-a", "name": "data-pvc"},
				},
				"status": map[string]any{"phase": "Bound"},
			},
			want: `{"schemaVersion":"1","kind":"persistentvolumes","name":"pv-1","uid":"uid-pv","createdAt":"2026-11-28T01:02:03Z","health":"healthy","status":"Bound","pv":{"phase":"Bound","capacityStorage":"20Gi","accessModes":["ReadWriteOnce"],"reclaimPolicy":"Delete","volumeMode":"Filesystem","storageClassName":"gp3","claimRef":{"kind":"persistentvolumeclaims","namespace":"team-a","name":"data-pvc"}}}`,
		},
		{
			name: "StorageClass",
			kind: domain.KindStorageClass,
			obj: map[string]any{
				"apiVersion": "storage.k8s.io/v1", "kind": "StorageClass",
				"metadata": map[string]any{
					"name": "gp3", "uid": "uid-sc", "creationTimestamp": "2026-11-28T01:02:03Z",
					"annotations": map[string]any{"storageclass.kubernetes.io/is-default-class": "true"},
				},
				"provisioner":          "ebs.csi.aws.com",
				"reclaimPolicy":        "Delete",
				"volumeBindingMode":    "WaitForFirstConsumer",
				"allowVolumeExpansion": true,
				"parameters":           map[string]any{"secretKey": "never-exported"},
			},
			want: `{"schemaVersion":"1","kind":"storageclasses","name":"gp3","uid":"uid-sc","createdAt":"2026-11-28T01:02:03Z","health":"healthy","status":"Default","storageClass":{"provisioner":"ebs.csi.aws.com","reclaimPolicy":"Delete","volumeBindingMode":"WaitForFirstConsumer","allowVolumeExpansion":true,"isDefault":true}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, ok := domain.Lookup(tc.kind)
			if !ok {
				t.Fatalf("missing kind %s", tc.kind)
			}
			sum := SummaryFromObjectScoped(info, &unstructured.Unstructured{Object: tc.obj}, scope)
			gotBytes, err := json.Marshal(sum)
			if err != nil {
				t.Fatal(err)
			}
			if string(gotBytes) != tc.want {
				t.Fatalf("%s golden JSON mismatch:\ngot:  %s\nwant: %s", tc.name, string(gotBytes), tc.want)
			}
		})
	}
}
