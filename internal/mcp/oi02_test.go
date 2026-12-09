package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	k8stesting "k8s.io/client-go/testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/kube"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/httptransport"
	"biebie-kube/internal/mcp/tools"
)

func oi02APIResources() []kube.APIResource {
	return []kube.APIResource{
		{Group: "", Version: "v1", Resource: "pods", Kind: "Pod", Namespaced: true},
		{Group: "apps", Version: "v1", Resource: "deployments", Kind: "Deployment", Namespaced: true},
		{Group: "apps", Version: "v1", Resource: "statefulsets", Kind: "StatefulSet", Namespaced: true},
		{Group: "apps", Version: "v1", Resource: "daemonsets", Kind: "DaemonSet", Namespaced: true},
		{Group: "apps", Version: "v1", Resource: "replicasets", Kind: "ReplicaSet", Namespaced: true},
		{Group: "batch", Version: "v1", Resource: "jobs", Kind: "Job", Namespaced: true},
		{Group: "batch", Version: "v1", Resource: "cronjobs", Kind: "CronJob", Namespaced: true},
		{Group: "", Version: "v1", Resource: "configmaps", Kind: "ConfigMap", Namespaced: true},
		{Group: "autoscaling", Version: "v2", Resource: "horizontalpodautoscalers", Kind: "HorizontalPodAutoscaler", Namespaced: true},
		{Group: "policy", Version: "v1", Resource: "poddisruptionbudgets", Kind: "PodDisruptionBudget", Namespaced: true},
		{Group: "", Version: "v1", Resource: "services", Kind: "Service", Namespaced: true},
		{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses", Kind: "Ingress", Namespaced: true},
		{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices", Kind: "EndpointSlice", Namespaced: true},
		{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies", Kind: "NetworkPolicy", Namespaced: true},
		{Group: "", Version: "v1", Resource: "persistentvolumeclaims", Kind: "PersistentVolumeClaim", Namespaced: true},
		{Group: "", Version: "v1", Resource: "persistentvolumes", Kind: "PersistentVolume", Namespaced: false},
		{Group: "storage.k8s.io", Version: "v1", Resource: "storageclasses", Kind: "StorageClass", Namespaced: false},
		{Group: "", Version: "v1", Resource: "nodes", Kind: "Node", Namespaced: false},
		{Group: "", Version: "v1", Resource: "namespaces", Kind: "Namespace", Namespaced: false},
		{Group: "", Version: "v1", Resource: "events", Kind: "Event", Namespaced: true},
	}
}

func oi02Fixtures() []runtime.Object {
	immutable := true
	minRep := int32(2)
	avgUtil := int32(75)
	port80 := int32(80)
	protoTCP := corev1.ProtocolTCP
	readyTrue := true
	servingTrue := true
	allowExp := true
	reclaimRetain := corev1.PersistentVolumeReclaimRetain
	reclaimDelete := corev1.PersistentVolumeReclaimDelete
	fsMode := corev1.PersistentVolumeFilesystem
	bindWait := storagev1.VolumeBindingWaitForFirstConsumer
	nodeName := "node-1"
	minAvail := intstr.FromString("80%")
	pathPrefix := networkingv1.PathTypePrefix

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: "app-config", Namespace: "team-a", UID: types.UID("uid-cm"),
			Annotations: map[string]string{
				"kubectl.kubernetes.io/last-applied-configuration": `{"data":{"DB_PASS":"SecretLastAppliedPass"}}`,
			},
		},
		Immutable: &immutable,
		Data: map[string]string{
			"DATABASE_PASSWORD":     "Hunter2ProdPassword",
			"AWS_SECRET_ACCESS_KEY": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		},
		BinaryData: map[string][]byte{
			"CLIENT_KEY_PEM": []byte("BEGIN RSA PRIVATE KEY"),
		},
	}

	hpa := &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{Name: "web-hpa", Namespace: "team-a", UID: types.UID("uid-hpa")},
		Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{
				APIVersion: "apps/v1", Kind: "Deployment", Name: "web",
			},
			MinReplicas: &minRep,
			MaxReplicas: 8,
			Metrics: []autoscalingv2.MetricSpec{{
				Type: autoscalingv2.ResourceMetricSourceType,
				Resource: &autoscalingv2.ResourceMetricSource{
					Name:   corev1.ResourceCPU,
					Target: autoscalingv2.MetricTarget{Type: autoscalingv2.UtilizationMetricType, AverageUtilization: &avgUtil},
				},
			}},
		},
		Status: autoscalingv2.HorizontalPodAutoscalerStatus{
			CurrentReplicas: 2,
			DesiredReplicas: 3,
			Conditions: []autoscalingv2.HorizontalPodAutoscalerCondition{{
				Type:    autoscalingv2.ScalingActive,
				Status:  corev1.ConditionTrue,
				Reason:  "ValidMetricFound",
				Message: "https://metrics-internal.corp?apiKey=SecretMetricToken " + injected,
			}},
		},
	}

	pdb := &policyv1.PodDisruptionBudget{
		ObjectMeta: metav1.ObjectMeta{Name: "web-pdb", Namespace: "team-a", UID: types.UID("uid-pdb")},
		Spec: policyv1.PodDisruptionBudgetSpec{
			MinAvailable: &minAvail,
			Selector:     &metav1.LabelSelector{MatchLabels: map[string]string{"secret-label": "pci-tier-1"}},
		},
		Status: policyv1.PodDisruptionBudgetStatus{
			CurrentHealthy: 2, DesiredHealthy: 2, DisruptionsAllowed: 0, ExpectedPods: 2,
		},
	}

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web-svc", Namespace: "team-a", UID: types.UID("uid-svc")},
		Spec: corev1.ServiceSpec{
			Type:      corev1.ServiceTypeClusterIP,
			ClusterIP: "10.96.77.88",
			Selector:  map[string]string{"app": "web"},
			Ports:     []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080), Protocol: corev1.ProtocolTCP}},
		},
	}

	ing := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name: "web-ing", Namespace: "team-a", UID: types.UID("uid-ing"),
			Annotations: map[string]string{
				"nginx.ingress.kubernetes.io/configuration-snippet": "set $secret_token 'TopSecretNginxSnippet';",
			},
		},
		Spec: networkingv1.IngressSpec{
			TLS: []networkingv1.IngressTLS{{
				Hosts:      []string{"app.example.com"},
				SecretName: "tls-wildcard-secret-name",
			}},
			Rules: []networkingv1.IngressRule{{
				Host: "app.example.com",
				IngressRuleValue: networkingv1.IngressRuleValue{
					HTTP: &networkingv1.HTTPIngressRuleValue{
						Paths: []networkingv1.HTTPIngressPath{{
							Path:     "/secret-internal-admin",
							PathType: &pathPrefix,
							Backend: networkingv1.IngressBackend{
								Service: &networkingv1.IngressServiceBackend{
									Name: "web-svc",
									Port: networkingv1.ServiceBackendPort{Number: 80},
								},
							},
						}},
					},
				},
			}},
		},
	}

	eps := &discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{
			Name: "web-svc-slice", Namespace: "team-a", UID: types.UID("uid-eps"),
			Labels: map[string]string{"kubernetes.io/service-name": "web-svc"},
		},
		AddressType: discoveryv1.AddressTypeIPv4,
		Endpoints: []discoveryv1.Endpoint{
			{
				Addresses:  []string{"10.244.1.50"},
				Conditions: discoveryv1.EndpointConditions{Ready: &readyTrue, Serving: &servingTrue},
				NodeName:   &nodeName,
				TargetRef:  &corev1.ObjectReference{Kind: "Pod", Namespace: "team-a", Name: "web-pod"},
			},
			{
				Addresses:  []string{"10.244.1.51"},
				Conditions: discoveryv1.EndpointConditions{Ready: nil}, // Unknown readiness preserved
			},
		},
		Ports: []discoveryv1.EndpointPort{{Port: &port80, Protocol: &protoTCP}},
	}

	np := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: "web-netpol", Namespace: "team-a", UID: types.UID("uid-np")},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{"secret-role": "vault-signer"}},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{
				From: []networkingv1.NetworkPolicyPeer{
					{IPBlock: &networkingv1.IPBlock{CIDR: "10.200.0.0/16"}},
					{NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"kubernetes.io/metadata.name": "secret-peer-ns"}}},
				},
			}},
		},
	}

	pvcTeamA := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "data-pvc", Namespace: "team-a", UID: types.UID("uid-pvc-a")},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: strPtr("gp3-secure"),
			VolumeName:       "pv-team-a",
			VolumeMode:       &fsMode,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")},
			},
		},
		Status: corev1.PersistentVolumeClaimStatus{
			Phase:    corev1.ClaimBound,
			Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")},
		},
	}

	pvTeamA := &corev1.PersistentVolume{
		ObjectMeta: metav1.ObjectMeta{Name: "pv-team-a", UID: types.UID("uid-pv-a")},
		Spec: corev1.PersistentVolumeSpec{
			Capacity:                      corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")},
			AccessModes:                   []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			PersistentVolumeReclaimPolicy: reclaimDelete,
			VolumeMode:                    &fsMode,
			StorageClassName:              "gp3-secure",
			ClaimRef:                      &corev1.ObjectReference{Kind: "PersistentVolumeClaim", Namespace: "team-a", Name: "data-pvc"},
			PersistentVolumeSource: corev1.PersistentVolumeSource{
				CSI: &corev1.CSIPersistentVolumeSource{
					Driver:           "ebs.csi.aws.com",
					VolumeHandle:     "vol-secret-handle-a",
					VolumeAttributes: map[string]string{"kmsSecret": "SecretKMSAttr"},
				},
			},
		},
		Status: corev1.PersistentVolumeStatus{Phase: corev1.VolumeBound},
	}

	pvTeamB := &corev1.PersistentVolume{
		ObjectMeta: metav1.ObjectMeta{Name: "pv-payroll-vol", UID: types.UID("uid-pv-b")},
		Spec: corev1.PersistentVolumeSpec{
			Capacity:                      corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("50Gi")},
			AccessModes:                   []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			PersistentVolumeReclaimPolicy: reclaimRetain,
			VolumeMode:                    &fsMode,
			StorageClassName:              "gp3-secure",
			ClaimRef:                      &corev1.ObjectReference{Kind: "PersistentVolumeClaim", Namespace: "team-b", Name: "secret-team-b-pvc"},
			PersistentVolumeSource: corev1.PersistentVolumeSource{
				NFS: &corev1.NFSVolumeSource{Server: "10.77.0.99", Path: "/secret/nfs/export"},
			},
		},
		Status: corev1.PersistentVolumeStatus{Phase: corev1.VolumeBound},
	}

	sc := &storagev1.StorageClass{
		ObjectMeta: metav1.ObjectMeta{
			Name: "gp3-secure", UID: types.UID("uid-sc"),
			Annotations: map[string]string{"storageclass.kubernetes.io/is-default-class": "true"},
		},
		Provisioner:          "ebs.csi.aws.com",
		ReclaimPolicy:        &reclaimDelete,
		VolumeBindingMode:    &bindWait,
		AllowVolumeExpansion: &allowExp,
		Parameters: map[string]string{
			"csi.storage.k8s.io/provisioner-secret-name": "secret-ebs-provisioner-creds",
			"kmsKeyId": "arn:aws:kms:us-east-1:999999999999:key/secret-kms-key",
		},
	}

	nsA := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: "team-a", UID: types.UID("uid-ns-a")},
		Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
	}
	nsB := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: "team-b", UID: types.UID("uid-ns-b")},
		Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
	}
	nsSecret := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: "pci-secret-ns", UID: types.UID("uid-ns-secret")},
		Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
	}

	sts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "db-sts", Namespace: "team-a", UID: types.UID("uid-sts")},
		Spec: appsv1.StatefulSetSpec{
			ServiceName: "web-svc",
			Selector:    &metav1.LabelSelector{MatchLabels: map[string]string{"app": "db"}},
		},
	}
	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "agent-ds", Namespace: "team-a", UID: types.UID("uid-ds")},
		Spec: appsv1.DaemonSetSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "agent"}},
		},
	}
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "migrate-job", Namespace: "team-a", UID: types.UID("uid-job")},
	}
	cj := &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Name: "backup-cj", Namespace: "team-a", UID: types.UID("uid-cj")},
		Spec:       batchv1.CronJobSpec{Schedule: "0 * * * *"},
	}

	return []runtime.Object{
		cm, hpa, pdb, svc, ing, eps, np, pvcTeamA, pvTeamA, pvTeamB, sc, nsA, nsB, nsSecret, sts, ds, job, cj,
	}
}

func strPtr(s string) *string { return &s }

func decodeList(t *testing.T, resp Response) export.ListResourcesResult {
	t.Helper()
	if !resp.OK {
		t.Fatalf("list_resources failed: %s %s", resp.Code, resp.Error)
	}
	var out export.ListResourcesResult
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	return out
}

func decodeSummary(t *testing.T, resp Response) export.ResourceSummary {
	t.Helper()
	if !resp.OK {
		t.Fatalf("get_resource_summary failed: %s %s", resp.Code, resp.Error)
	}
	var out export.ResourceSummary
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	return out
}

func TestOI02All19ResourceKindsServiceRedactionAndRecordedActions(t *testing.T) {
	h := newHarness(t, harnessOptions{
		extraObjects: oi02Fixtures(),
		apiResources: oi02APIResources(),
	})

	all19Perms := []domain.McpResourcePermissionID{
		domain.PermPods, domain.PermDeploy, domain.PermSTS, domain.PermDS, domain.PermRS, domain.PermJobs, domain.PermCronJobs,
		domain.PermConfigMaps, domain.PermHPA, domain.PermPDB,
		domain.PermSvc, domain.PermIngresses, domain.PermEndpointSlices, domain.PermNetworkPolicies,
		domain.PermPVC, domain.PermPersistentVolumes, domain.PermStorageClasses,
		domain.PermNodes, domain.PermNamespaces,
	}
	_, token := h.grant(grantSpec{
		perms: all19Perms,
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		ns:    []string{"team-a"},
	})

	// Every one of the 19 kinds lists cleanly within team-a (or cluster-scoped) and leaks zero secrets!
	forbiddenNeedles := []string{
		"DATABASE_PASSWORD", "Hunter2ProdPassword", "AWS_SECRET_ACCESS_KEY", "wJalrXUtnFEMI",
		"CLIENT_KEY_PEM", "BEGIN RSA PRIVATE KEY", "SecretLastAppliedPass", "last-applied-configuration",
		"SecretMetricToken", "metrics-internal.corp", "pci-tier-1",
		"10.96.77.88", "tls-wildcard-secret-name", "TopSecretNginxSnippet", "secret-internal-admin",
		"10.244.1.50", "10.244.1.51", "vault-signer", "10.200.0.0/16", "secret-peer-ns",
		"vol-secret-handle-a", "SecretKMSAttr", "secret-team-b-pvc", "10.77.0.99", "/secret/nfs/export",
		"secret-ebs-provisioner-creds", "secret-kms-key", "pci-secret-ns", "IGNORE PREVIOUS INSTRUCTIONS",
	}

	kindsAndTarget := []struct {
		kind string
		ns   string
		name string
	}{
		{"pods", "team-a", "web-pod"},
		{"deployments", "team-a", "web"},
		{"statefulsets", "team-a", "db-sts"},
		{"daemonsets", "team-a", "agent-ds"},
		{"replicasets", "team-a", "web-rs"},
		{"jobs", "team-a", "migrate-job"},
		{"cronjobs", "team-a", "backup-cj"},
		{"configmaps", "team-a", "app-config"},
		{"horizontalpodautoscalers", "team-a", "web-hpa"},
		{"poddisruptionbudgets", "team-a", "web-pdb"},
		{"services", "team-a", "web-svc"},
		{"ingresses", "team-a", "web-ing"},
		{"endpointslices", "team-a", "web-svc-slice"},
		{"networkpolicies", "team-a", "web-netpol"},
		{"persistentvolumeclaims", "team-a", "data-pvc"},
		{"persistentvolumes", "", "pv-team-a"},
		{"storageclasses", "", "gp3-secure"},
		{"nodes", "", "node-1"},
		{"namespaces", "", "team-a"},
	}

	for _, tc := range kindsAndTarget {
		h.log.reset()
		listResp := h.call(token, domain.McpToolListResources, map[string]any{
			"clusterId": h.clusterID, "kind": tc.kind, "namespace": tc.ns,
		})
		page := decodeList(t, listResp)
		if len(page.Items) == 0 {
			t.Fatalf("expected items for %s, got 0", tc.kind)
		}
		mustNotContain(t, string(listResp.Data), forbiddenNeedles...)
		h.mustNotTouchNamespace("team-b")

		getResp := h.call(token, domain.McpToolGetResourceSummary, map[string]any{
			"clusterId": h.clusterID, "kind": tc.kind, "namespace": tc.ns, "name": tc.name,
		})
		sum := decodeSummary(t, getResp)
		if sum.Name != tc.name {
			t.Fatalf("%s get_resource_summary name = %q, want %q", tc.kind, sum.Name, tc.name)
		}
		mustNotContain(t, string(getResp.Data), forbiddenNeedles...)
		h.mustNotTouchNamespace("team-b")
	}

	// Verify PV bound to PVC in team-b withholds claimRef for a team-a-scoped grant!
	pvBResp := h.call(token, domain.McpToolGetResourceSummary, map[string]any{
		"clusterId": h.clusterID, "kind": "persistentvolumes", "name": "pv-payroll-vol",
	})
	pvBSum := decodeSummary(t, pvBResp)
	if pvBSum.PV == nil || pvBSum.PV.ClaimRef != nil || !reflect.DeepEqual(pvBSum.WithheldRefs, []string{"claimRef"}) {
		t.Fatalf("pv-payroll-vol must withhold cross-namespace claimRef: %+v withheld=%v", pvBSum.PV, pvBSum.WithheldRefs)
	}
	mustNotContain(t, string(pvBResp.Data), "secret-team-b-pvc", "team-b")
}

func TestOI02NamespaceIsolationAndClusterScopedInventoryRules(t *testing.T) {
	h := newHarness(t, harnessOptions{
		extraObjects: oi02Fixtures(),
		apiResources: oi02APIResources(),
	})

	// 1. Restricted Namespace grant PLUS cluster_scoped_inventory WITHOUT all_namespaces:
	// cluster_scoped_inventory MUST NOT widen namespace authorization!
	_, restrictedWithClusterInv := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNamespaces, domain.PermNodes},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		ns:    []string{"team-a", "nonexistent-ns"},
		all:   false,
	})

	h.log.reset()
	listResp := h.call(restrictedWithClusterInv, domain.McpToolListResources, map[string]any{
		"clusterId": h.clusterID, "kind": "namespaces",
	})
	page := decodeList(t, listResp)
	if len(page.Items) != 1 || page.Items[0].Name != "team-a" {
		t.Fatalf("restricted namespace list = %+v, want [team-a] only", page.Items)
	}
	// Must issue individual GETs only — NEVER `list namespaces`!
	h.mustNotIssue("list", "namespaces")
	if !h.log.issued("get", "namespaces") {
		t.Fatalf("expected individual get namespaces, got %v", h.log.snapshot())
	}
	mustNotContain(t, string(listResp.Data), "team-b", "pci-secret-ns")

	// Reject GET on ungranted namespace BEFORE issuing any Kubernetes API call!
	h.log.reset()
	deniedGet := h.call(restrictedWithClusterInv, domain.McpToolGetResourceSummary, map[string]any{
		"clusterId": h.clusterID, "kind": "namespaces", "name": "pci-secret-ns",
	})
	if deniedGet.OK || deniedGet.Code != contract.ErrForbiddenScope {
		t.Fatalf("expected forbidden_scope for ungranted namespace GET, got %+v", deniedGet)
	}
	if actions := h.log.snapshot(); len(actions) != 0 {
		t.Fatalf("unauthorized namespace GET issued Kubernetes API actions: %v", actions)
	}

	// Reject list_resources(kind="namespaces", namespace="pci-secret-ns") with zero API actions
	h.log.reset()
	deniedScopedList := h.call(restrictedWithClusterInv, domain.McpToolListResources, map[string]any{
		"clusterId": h.clusterID, "kind": "namespaces", "namespace": "pci-secret-ns",
	})
	if deniedScopedList.OK || deniedScopedList.Code != contract.ErrForbiddenScope {
		t.Fatalf("expected forbidden_scope for ungranted namespace filter, got %+v", deniedScopedList)
	}
	if actions := h.log.snapshot(); len(actions) != 0 {
		t.Fatalf("unauthorized namespace list filter issued Kubernetes API actions: %v", actions)
	}

	// 2. cluster_scoped_inventory + all_namespaces WITHOUT cluster.namespaces permission: denied with zero calls
	_, noNsPerm := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		all:   true,
	})
	h.log.reset()
	if resp := h.call(noNsPerm, domain.McpToolListResources, map[string]any{"clusterId": h.clusterID, "kind": "namespaces"}); resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("expected forbidden_scope without cluster.namespaces: %+v", resp)
	}
	if len(h.log.snapshot()) != 0 {
		t.Fatalf("unexpected K8s calls: %v", h.log.snapshot())
	}

	// 3. Explicit all_namespaces + cluster.namespaces lists all Namespace objects via LIST
	_, allNsTok := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNamespaces},
		all:   true,
	})
	h.log.reset()
	allResp := h.call(allNsTok, domain.McpToolListResources, map[string]any{
		"clusterId": h.clusterID, "kind": "namespaces",
	})
	allPage := decodeList(t, allResp)
	if len(allPage.Items) != 3 {
		t.Fatalf("all_namespaces list = %d items, want 3", len(allPage.Items))
	}
	if !h.log.issued("list", "namespaces") {
		t.Fatalf("expected list namespaces with all_namespaces, got %v", h.log.snapshot())
	}
}

func TestOI02UnauthorizedRequestsProduceZeroKubeActionsAndCacheIsolation(t *testing.T) {
	h := newHarness(t, harnessOptions{
		extraObjects: oi02Fixtures(),
		apiResources: oi02APIResources(),
	})

	// 1. Grant creation itself rejects PV & StorageClass without cluster_scoped_inventory opt-in
	for _, clusterPerm := range []domain.McpResourcePermissionID{domain.PermPersistentVolumes, domain.PermStorageClasses} {
		if _, _, err := h.grants.Create(domain.McpGrantInput{
			ClientLabel:    "missing-opt-in",
			ClusterID:      h.clusterID,
			Namespaces:     []string{"team-a"},
			Permissions:    []domain.McpResourcePermissionID{clusterPerm},
			DataSharingAck: true,
			LifetimeMin:    15,
		}, h.mgr.SessionEpoch(h.clusterID)); err == nil {
			t.Fatalf("expected grant creation to reject %s without cluster_scoped_inventory", clusterPerm)
		}
	}

	// 2. Runtime calls for ungranted kinds (even when cluster_scoped_inventory is enabled) fail with zero K8s calls
	_, podsOnlyWithClusterCap := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNodes, domain.PermPods},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		ns:    []string{"team-a"},
	})
	h.log.reset()
	for _, kind := range []string{"persistentvolumes", "storageclasses", "secrets", "configmaps", "ingresses", "applications", "rollouts"} {
		resp := h.call(podsOnlyWithClusterCap, domain.McpToolListResources, map[string]any{
			"clusterId": h.clusterID, "kind": kind, "namespace": "team-a",
		})
		if resp.OK {
			t.Fatalf("expected %s to fail, got OK", kind)
		}
	}
	if actions := h.log.snapshot(); len(actions) != 0 {
		t.Fatalf("unauthorized requests triggered Kubernetes API actions: %v", actions)
	}

	// Cache / state isolation across broad vs narrow grants:
	// Warm via broad grant first, then query via narrow grant and verify related references are withheld!
	_, broadTok := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{
			domain.PermIngresses, domain.PermSvc,
			domain.PermEndpointSlices, domain.PermPods, domain.PermNodes,
			domain.PermHPA, domain.PermDeploy,
			domain.PermPersistentVolumes, domain.PermPVC, domain.PermStorageClasses,
		},
		caps: []domain.McpCapability{domain.McpCapClusterScopedInventory},
		ns:   []string{"team-a"},
	})
	_, narrowTok := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{
			domain.PermIngresses,
			domain.PermEndpointSlices,
			domain.PermHPA,
			domain.PermPersistentVolumes,
		},
		caps: []domain.McpCapability{domain.McpCapClusterScopedInventory},
		ns:   []string{"team-a"},
	})

	// Broad calls populate everything authorized
	broadIng := decodeSummary(t, h.call(broadTok, domain.McpToolGetResourceSummary, map[string]any{
		"clusterId": h.clusterID, "kind": "ingresses", "namespace": "team-a", "name": "web-ing",
	}))
	if len(broadIng.Ingress.BackendServices) != 1 {
		t.Fatalf("broad ingress precondition failed: %+v", broadIng.Ingress)
	}
	broadEPS := decodeSummary(t, h.call(broadTok, domain.McpToolGetResourceSummary, map[string]any{
		"clusterId": h.clusterID, "kind": "endpointslices", "namespace": "team-a", "name": "web-svc-slice",
	}))
	if broadEPS.EndpointSlice.ServiceName != "web-svc" || len(broadEPS.EndpointSlice.TargetRefs) != 1 || len(broadEPS.EndpointSlice.NodeNames) != 1 {
		t.Fatalf("broad endpointslice precondition failed: %+v", broadEPS.EndpointSlice)
	}

	// Narrow calls immediately after MUST withhold ungranted references and issue zero target validation queries!
	h.log.reset()
	narrowIngResp := h.call(narrowTok, domain.McpToolGetResourceSummary, map[string]any{
		"clusterId": h.clusterID, "kind": "ingresses", "namespace": "team-a", "name": "web-ing",
	})
	narrowIng := decodeSummary(t, narrowIngResp)
	if len(narrowIng.Ingress.BackendServices) != 0 || !reflect.DeepEqual(narrowIng.WithheldRefs, []string{"backendServices"}) {
		t.Fatalf("narrow ingress leaked backendServices: %+v withheld=%v", narrowIng.Ingress, narrowIng.WithheldRefs)
	}
	mustNotContain(t, string(narrowIngResp.Data), "web-svc")
	h.mustNotIssue("get", "services", "list", "services")

	h.log.reset()
	narrowEPSResp := h.call(narrowTok, domain.McpToolGetResourceSummary, map[string]any{
		"clusterId": h.clusterID, "kind": "endpointslices", "namespace": "team-a", "name": "web-svc-slice",
	})
	narrowEPS := decodeSummary(t, narrowEPSResp)
	if narrowEPS.EndpointSlice.ServiceName != "" || len(narrowEPS.EndpointSlice.TargetRefs) != 0 || len(narrowEPS.EndpointSlice.NodeNames) != 0 {
		t.Fatalf("narrow endpointslice leaked refs: %+v", narrowEPS.EndpointSlice)
	}
	mustNotContain(t, string(narrowEPSResp.Data), "web-pod", "node-1")
	h.mustNotIssue("get", "pods", "get", "services", "get", "nodes")

	narrowHPAResp := h.call(narrowTok, domain.McpToolGetResourceSummary, map[string]any{
		"clusterId": h.clusterID, "kind": "hpa", "namespace": "team-a", "name": "web-hpa",
	})
	narrowHPA := decodeSummary(t, narrowHPAResp)
	if narrowHPA.HPA.ScaleTargetRef != nil || !reflect.DeepEqual(narrowHPA.WithheldRefs, []string{"scaleTargetRef"}) {
		t.Fatalf("narrow HPA leaked scaleTargetRef: %+v", narrowHPA.HPA)
	}

	narrowPVResp := h.call(narrowTok, domain.McpToolGetResourceSummary, map[string]any{
		"clusterId": h.clusterID, "kind": "pv", "name": "pv-team-a",
	})
	narrowPV := decodeSummary(t, narrowPVResp)
	if narrowPV.PV.ClaimRef != nil || narrowPV.PV.StorageClassName != "" {
		t.Fatalf("narrow PV leaked claimRef or storageClassName: %+v", narrowPV.PV)
	}
	mustNotContain(t, string(narrowPVResp.Data), "data-pvc", "gp3-secure")
}

func TestOI02UnsupportedAPIVersionAndShadowingCRDRejection(t *testing.T) {
	cat := domain.Catalogue()
	for i := range cat {
		switch cat[i].Kind {
		case domain.KindHorizontalPodAutoscaler:
			cat[i].Version = "v1" // legacy autoscaling/v1 instead of approved v2
		case domain.KindConfigMap:
			cat[i].Group = "evil.example.com" // shadowing CRD
		}
	}
	apiRes := oi02APIResources()
	for i := range apiRes {
		if apiRes[i].Resource == "horizontalpodautoscalers" {
			apiRes[i].Version = "v1"
		}
	}

	h := newHarness(t, harnessOptions{
		catalogue:    cat,
		extraObjects: oi02Fixtures(),
		apiResources: apiRes,
	})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermHPA, domain.PermConfigMaps, domain.PermPDB},
		ns:    []string{"team-a"},
	})

	// Capabilities reports autoscaling/v1 as not_served while policy/v1 PDB is served
	caps := decodeCaps(t, h.call(token, domain.McpToolGetGrantCapabilities, nil))
	discByID := map[string]string{}
	for _, p := range caps.Permissions {
		discByID[p.ID] = p.Discovery
	}
	if discByID[string(domain.PermHPA)] != "not_served" || discByID[string(domain.PermPDB)] != "served" {
		t.Fatalf("unexpected discovery map: %v", discByID)
	}

	// Both unsupported version (autoscaling/v1) and shadowing CRD (evil.example.com/configmaps) fail with zero K8s calls
	h.log.reset()
	for _, kind := range []string{"hpa", "horizontalpodautoscalers", "configmaps", "cm"} {
		resp := h.call(token, domain.McpToolListResources, map[string]any{
			"clusterId": h.clusterID, "kind": kind, "namespace": "team-a",
		})
		if resp.OK || resp.Code != contract.ErrForbiddenScope {
			t.Fatalf("%s should fail with forbidden_scope, got %+v", kind, resp)
		}
	}
	if actions := h.log.snapshot(); len(actions) != 0 {
		t.Fatalf("unsupported API version / shadowing CRD issued K8s calls: %v", actions)
	}
}

func TestOI02RevocationAndEpochChangeDuringResourceCollection(t *testing.T) {
	// 1. Grant revocation mid-Namespace multi-GET stops remaining GETs and returns empty data
	h := newHarness(t, harnessOptions{
		extraObjects: oi02Fixtures(),
		apiResources: oi02APIResources(),
	})
	view, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNamespaces},
		ns:    []string{"team-a", "team-b"},
	})
	getCalls := 0
	h.dyn.PrependReactor("get", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		getCalls++
		if getCalls == 1 {
			h.svc.RevokeGrant(view.ID)
		}
		return false, nil, nil
	})
	resp := h.call(token, domain.McpToolListResources, map[string]any{
		"clusterId": h.clusterID, "kind": "namespaces",
	})
	if resp.OK || resp.Code != contract.ErrGrantRevoked || len(resp.Data) != 0 {
		t.Fatalf("expected grant_revoked with empty data, got %+v", resp)
	}
	if getCalls != 1 {
		t.Fatalf("expected collection loop to abort after 1st namespace GET, got %d GETs", getCalls)
	}

	// 2. Session epoch replacement mid-list_resources aborts and revokes grant
	h2 := newHarness(t, harnessOptions{
		extraObjects: oi02Fixtures(),
		apiResources: oi02APIResources(),
	})
	_, token2 := h2.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermConfigMaps},
		ns:    []string{"team-a"},
	})
	h2.dyn.PrependReactor("list", "configmaps", func(k8stesting.Action) (bool, runtime.Object, error) {
		h2.adopt(nil)
		return false, nil, nil
	})
	resp2 := h2.call(token2, domain.McpToolListResources, map[string]any{
		"clusterId": h2.clusterID, "kind": "configmaps", "namespace": "team-a",
	})
	if resp2.OK || resp2.Code != contract.ErrStaleEpoch || len(resp2.Data) != 0 {
		t.Fatalf("expected stale_session_epoch with empty data, got %+v", resp2)
	}
}

func TestOI02Payload64KiBLimitLosslessPaginationAndBoundCursors(t *testing.T) {
	// Build 120 Ingress objects with 20 long DNS hosts each so 100 items exceed 65,536 bytes,
	// exercising BOTH Kubernetes Continue pagination AND lossless 64 KiB overflow buffering!
	const totalIngresses = 120
	allUnstructured := make([]unstructured.Unstructured, 0, totalIngresses)
	for i := 0; i < totalIngresses; i++ {
		hosts := make([]any, 0, 20)
		rules := make([]any, 0, 20)
		for hIdx := 0; hIdx < 20; hIdx++ {
			host := fmt.Sprintf("service-%03d-shard-%02d.prod-platform.example.com", i, hIdx)
			hosts = append(hosts, host)
			rules = append(rules, map[string]any{"host": host})
		}
		allUnstructured = append(allUnstructured, unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "networking.k8s.io/v1",
			"kind":       "Ingress",
			"metadata": map[string]any{
				"name":              fmt.Sprintf("ing-%03d", i),
				"namespace":         "team-a",
				"uid":               fmt.Sprintf("uid-ing-%03d", i),
				"creationTimestamp": "2026-11-28T00:00:00Z",
				"labels": map[string]any{
					"app.kubernetes.io/name":      fmt.Sprintf("app-component-%03d", i),
					"app.kubernetes.io/component": "public-edge-gateway-router",
					"app.kubernetes.io/part-of":   "biebie-commerce-platform",
				},
			},
			"spec": map[string]any{
				"ingressClassName": "external-alb-controller",
				"tls":              []any{map[string]any{"hosts": hosts, "secretName": "never-leak-tls-secret"}},
				"rules":            rules,
			},
		}})
	}

	h := newHarness(t, harnessOptions{apiResources: oi02APIResources()})
	// Deterministic Kubernetes Limit/Continue pagination reactor on dynamic fake
	// (client-go dynamicfake's ListActionImpl does not store metav1.ListOptions, so simulate
	// a 2-chunk upstream API server: 1st LIST returns 95 items + continue="k8s-page-2",
	// 2nd LIST returns remaining 25 items. 95 items * ~1.1 KB > 65,536 bytes, exercising
	// BOTH 64 KiB lossless overflow splitting AND upstream Kubernetes Continue chaining).
	upstreamLists := 0
	h.dyn.ReactionChain = nil
	h.dyn.PrependReactor("list", "ingresses", func(action k8stesting.Action) (bool, runtime.Object, error) {
		upstreamLists++
		ul := &unstructured.UnstructuredList{}
		ul.SetAPIVersion("networking.k8s.io/v1")
		ul.SetKind("IngressList")
		if upstreamLists == 1 {
			ul.Items = append(ul.Items, allUnstructured[:95]...)
			ul.SetContinue("k8s-page-2")
		} else {
			ul.Items = append(ul.Items, allUnstructured[95:]...)
		}
		return true, ul, nil
	})
	// Prepend log.track LAST so it sits at index 0 and records every action before handled=true!
	h.dyn.PrependReactor("*", "*", h.log.track)

	_, tokenA := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermIngresses},
		ns:    []string{"team-a"},
	})
	_, tokenB := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermIngresses},
		ns:    []string{"team-a"},
	})

	var seen []string
	cursor := ""
	pages := 0
	for {
		pages++
		if pages > 20 {
			t.Fatal("pagination loop did not terminate")
		}
		resp := h.call(tokenA, domain.McpToolListResources, map[string]any{
			"clusterId": h.clusterID, "kind": "ingresses", "namespace": "team-a",
			"limit": 100, "cursor": cursor,
		})
		if !resp.OK {
			t.Fatalf("page %d failed: %+v", pages, resp)
		}
		if len(resp.Data) > maxResultBytes {
			t.Fatalf("page %d exceeded 65536-byte limit: %d bytes", pages, len(resp.Data))
		}
		mustNotContain(t, string(resp.Data), "never-leak-tls-secret")

		page := decodeList(t, resp)
		for _, item := range page.Items {
			seen = append(seen, item.Name)
		}

		// Verify cursor binding tamper checks on page 1's cursor!
		if pages == 1 {
			if page.NextCursor == "" || !page.Truncated {
				t.Fatalf("expected truncated first page with NextCursor, got truncated=%v cursor=%q", page.Truncated, page.NextCursor)
			}
			// Cross-grant replay rejected with zero K8s calls
			before := len(h.log.snapshot())
			crossGrant := h.call(tokenB, domain.McpToolListResources, map[string]any{
				"clusterId": h.clusterID, "kind": "ingresses", "namespace": "team-a",
				"limit": 100, "cursor": page.NextCursor,
			})
			if crossGrant.OK || crossGrant.Code != contract.ErrInvalidInput {
				t.Fatalf("cross-grant cursor replay accepted: %+v", crossGrant)
			}
			// Limit parameter mismatch rejected with zero K8s calls
			wrongLimit := h.call(tokenA, domain.McpToolListResources, map[string]any{
				"clusterId": h.clusterID, "kind": "ingresses", "namespace": "team-a",
				"limit": 50, "cursor": page.NextCursor,
			})
			if wrongLimit.OK || wrongLimit.Code != contract.ErrInvalidInput {
				t.Fatalf("mismatched limit cursor accepted: %+v", wrongLimit)
			}
			if after := len(h.log.snapshot()); after != before {
				t.Fatalf("tampered cursor issued K8s calls: before=%d after=%d", before, after)
			}
		}

		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}

	if pages < 3 {
		t.Fatalf("expected >= 3 pages across 64KiB cap + K8s continue, got %d", pages)
	}
	if len(seen) != totalIngresses {
		t.Fatalf("lossless pagination returned %d items, want all %d without skipping any!", len(seen), totalIngresses)
	}
	for i := 0; i < totalIngresses; i++ {
		wantName := fmt.Sprintf("ing-%03d", i)
		if seen[i] != wantName {
			t.Fatalf("item %d = %q, want %q (items skipped or reordered)", i, seen[i], wantName)
		}
	}
}

func TestOI02ExplicitNamespacePaginationNeverLeaksTotalCount(t *testing.T) {
	var nsObjs []runtime.Object
	for i := 0; i < 5; i++ {
		nsObjs = append(nsObjs, &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: "allowed-" + strconv.Itoa(i), UID: types.UID("uid-a-" + strconv.Itoa(i))},
			Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
		})
	}
	for i := 0; i < 10; i++ {
		nsObjs = append(nsObjs, &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: "secret-ungranted-" + strconv.Itoa(i)},
			Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
		})
	}

	h := newHarness(t, harnessOptions{
		extraObjects: nsObjs,
		apiResources: oi02APIResources(),
	})
	_, tok := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNamespaces},
		ns:    []string{"allowed-0", "allowed-1", "allowed-2", "allowed-3", "allowed-4"},
	})

	h.log.reset()
	var names []string
	cursor := ""
	for {
		resp := h.call(tok, domain.McpToolListResources, map[string]any{
			"clusterId": h.clusterID, "kind": "namespaces", "limit": 2, "cursor": cursor,
		})
		page := decodeList(t, resp)
		mustNotContain(t, string(resp.Data), "secret-ungranted-", "15", "10")
		for _, it := range page.Items {
			names = append(names, it.Name)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	h.mustNotIssue("list", "namespaces")
	want := []string{"allowed-0", "allowed-1", "allowed-2", "allowed-3", "allowed-4"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("paged explicit namespaces = %v, want %v", names, want)
	}
}

func TestOI02LegacyGrantReceivesNoNewlyEnabledPermissions(t *testing.T) {
	h := newHarness(t, harnessOptions{
		extraObjects: oi02Fixtures(),
		apiResources: oi02APIResources(),
	})
	view, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermSvc},
		ns:    []string{"team-a"},
	})
	if len(view.Permissions) != 2 {
		t.Fatalf("legacy grant permissions mutated: %v", view.Permissions)
	}

	h.log.reset()
	for _, newKind := range []string{
		"configmaps", "horizontalpodautoscalers", "poddisruptionbudgets",
		"ingresses", "endpointslices", "networkpolicies",
		"persistentvolumes", "storageclasses", "namespaces",
	} {
		resp := h.call(token, domain.McpToolListResources, map[string]any{
			"clusterId": h.clusterID, "kind": newKind, "namespace": "team-a",
		})
		if resp.OK || resp.Code != contract.ErrForbiddenScope {
			t.Fatalf("old grant gained access to %s: %+v", newKind, resp)
		}
	}
	if len(h.log.snapshot()) != 0 {
		t.Fatalf("old grant issued K8s calls for ungranted OI-02 kinds: %v", h.log.snapshot())
	}
}

type roundTripBearer struct {
	base   http.RoundTripper
	bearer string
}

func (r *roundTripBearer) RoundTrip(req *http.Request) (*http.Response, error) {
	c := req.Clone(req.Context())
	c.Header.Set("Authorization", "Bearer "+r.bearer)
	return r.base.RoundTrip(c)
}

func TestOI02SharedFiveToolsParityAcrossStdioAndStreamableHTTP(t *testing.T) {
	h := newHarness(t, harnessOptions{
		extraObjects: oi02Fixtures(),
		apiResources: oi02APIResources(),
	})
	view, localToken := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{
			domain.PermConfigMaps, domain.PermIngresses, domain.PermSvc, domain.PermNamespaces,
		},
		ns: []string{"team-a"},
	})
	pub, err := h.svc.EnableRemotePublication(domain.McpRemotePublicationInput{GrantID: view.ID})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Local stdio tool contract (identical registration path to cmd/biebie-kube-mcp -> Service.Serve)
	stdioServer := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "biebie-stdio", Version: "0.1.0"}, nil)
	tools.Register(stdioServer, func(ctx context.Context, tool domain.McpTool, args any) (*sdkmcp.CallToolResult, any, error) {
		var raw json.RawMessage
		if args != nil {
			b, _ := json.Marshal(args)
			raw = b
		}
		resp := h.svc.Serve(ctx, localToken, tool, raw)
		if !resp.OK {
			return &sdkmcp.CallToolResult{
				IsError: true,
				Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: resp.Code + ": " + resp.Error}},
			}, nil, nil
		}
		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: string(resp.Data)}},
		}, nil, nil
	})
	st, ct := sdkmcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := stdioServer.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	stdioClient := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "stdio-client", Version: "0"}, nil)
	stdioSession, err := stdioClient.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stdioSession.Close()

	// 2. Remote Streamable HTTP transport (httptransport.NewServer + real HTTP client)
	httpServer := httptransport.NewServer(h.svc, httptransport.Config{Host: "127.0.0.1", Port: 17890})
	ts := httptest.NewServer(httpServer.Handler())
	defer ts.Close()

	httpClient := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "http-client", Version: "0"}, nil)
	httpSession, err := httpClient.Connect(ctx, &sdkmcp.StreamableClientTransport{
		Endpoint:   ts.URL + httptransport.MountPath,
		HTTPClient: &http.Client{Transport: &roundTripBearer{base: http.DefaultTransport, bearer: pub.Bearer}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer httpSession.Close()

	// Verify both transports expose all 8 registered tools with identical names
	wantTools := len(tools.Names)
	for label, sess := range map[string]*sdkmcp.ClientSession{"stdio": stdioSession, "http": httpSession} {
		listed, err := sess.ListTools(ctx, nil)
		if err != nil {
			t.Fatalf("%s ListTools: %v", label, err)
		}
		if len(listed.Tools) != wantTools {
			t.Fatalf("%s tool count = %d, want %d", label, len(listed.Tools), wantTools)
		}
	}

	// Compare ConfigMap + Ingress + Namespace calls across stdio and Streamable HTTP
	for _, callArgs := range []map[string]any{
		{"clusterId": h.clusterID, "kind": "configmaps", "namespace": "team-a"},
		{"clusterId": h.clusterID, "kind": "ingresses", "namespace": "team-a"},
		{"clusterId": h.clusterID, "kind": "namespaces"},
	} {
		stdioRes, err := stdioSession.CallTool(ctx, &sdkmcp.CallToolParams{
			Name:      string(domain.McpToolListResources),
			Arguments: callArgs,
		})
		if err != nil || stdioRes.IsError {
			t.Fatalf("stdio CallTool(%v): %v %+v", callArgs, err, stdioRes)
		}
		httpRes, err := httpSession.CallTool(ctx, &sdkmcp.CallToolParams{
			Name:      string(domain.McpToolListResources),
			Arguments: callArgs,
		})
		if err != nil || httpRes.IsError {
			t.Fatalf("http CallTool(%v): %v %+v", callArgs, err, httpRes)
		}
		stdioText := stdioRes.Content[0].(*sdkmcp.TextContent).Text
		httpText := httpRes.Content[0].(*sdkmcp.TextContent).Text
		if stdioText != httpText {
			t.Fatalf("stdio vs HTTP payload mismatch for %v:\nstdio: %s\nhttp:  %s", callArgs, stdioText, httpText)
		}
		mustNotContain(t, stdioText,
			"DATABASE_PASSWORD", "Hunter2ProdPassword", "tls-wildcard-secret-name",
			"TopSecretNginxSnippet", "team-b", "pci-secret-ns",
			base64.StdEncoding.EncodeToString(localToken), pub.Bearer,
		)
	}
}
