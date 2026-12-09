package export

import (
	"regexp"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/resources"
)

// SummaryFromObject builds a safe summary with a deny-by-default reference scope.
func SummaryFromObject(info domain.KindInfo, obj *unstructured.Unstructured) ResourceSummary {
	return SummaryFromObjectScoped(info, obj, ProjectionScope{})
}

// SummaryFromObjectScoped builds a safe summary without free-text controller
// messages, gating cross-resource references through scope.
func SummaryFromObjectScoped(info domain.KindInfo, obj *unstructured.Unstructured, scope ProjectionScope) ResourceSummary {
	row := resources.Row(info, obj)
	terminating := obj.GetDeletionTimestamp() != nil
	out := ResourceSummary{
		SchemaVersion: domain.McpSchemaVersion,
		Kind:          string(info.Kind),
		Namespace:     cleanObjectName(obj.GetNamespace()),
		Name:          cleanRequiredName(obj.GetName()),
		UID:           cleanObjectName(string(obj.GetUID())),
		CreatedAt:     obj.GetCreationTimestamp().Time.UTC(),
		Terminating:   terminating,
		Health:        string(row.Health),
		Status:        enumStatus(row.Status),
		SafeLabels:    extractSafeLabels(obj.GetLabels()),
	}
	if row.Fields != nil {
		if v := row.Fields["ready"]; v != "" {
			out.Ready = cleanEnum(v)
		}
		if v := row.Fields["restarts"]; v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				out.Restarts = n
			}
		}
	}

	var withheld withheldSet
	applyDefaultStatus := func(s string) {
		if !terminating && (row.Status == "" || out.Status == "unknown") && s != "" {
			out.Status = enumStatus(s)
		}
	}

	switch info.Kind {
	case domain.KindPod:
		out.Containers, out.Pod = projectPod(obj, scope, &withheld)
	case domain.KindDeployment:
		out.Replicas, out.Workload = projectDeployment(obj)
	case domain.KindStatefulSet:
		out.Replicas, out.Workload = projectStatefulSet(obj, scope, &withheld)
	case domain.KindDaemonSet:
		out.Replicas, out.Workload = projectDaemonSet(obj)
	case domain.KindReplicaSet:
		out.Replicas, out.Workload = projectReplicaSet(obj, scope, &withheld)
	case domain.KindJob:
		out.Workload = projectJob(obj, scope, &withheld)
	case domain.KindCronJob:
		out.Workload = projectCronJob(obj)
	case domain.KindHorizontalPodAutoscaler:
		out.HPA = projectHPA(obj, scope, &withheld)
	case domain.KindPodDisruptionBudget:
		out.PDB = projectPDB(obj)
	case domain.KindConfigMap:
		cm, st := projectConfigMap(obj)
		out.ConfigMap = cm
		applyDefaultStatus(st)
	case domain.KindService:
		out.Service = projectService(obj)
	case domain.KindIngress:
		ing, st := projectIngress(obj, scope, &withheld)
		out.Ingress = ing
		applyDefaultStatus(st)
		// Do not infer live network connectivity from Ingress spec/LB metadata alone.
		if !terminating {
			out.Health = string(domain.HealthUnknown)
		}
	case domain.KindEndpointSlice:
		out.EndpointSlice = projectEndpointSlice(obj, scope, &withheld)
	case domain.KindNetworkPolicy:
		out.NetworkPolicy = projectNetworkPolicy(obj)
	case domain.KindPersistentVolumeClaim:
		out.PVC = projectPVC(obj, scope, &withheld)
	case domain.KindPersistentVolume:
		out.PV = projectPV(obj, scope, &withheld)
	case domain.KindStorageClass:
		sc, st := projectStorageClass(obj)
		out.StorageClass = sc
		applyDefaultStatus(st)
	case domain.KindNode:
		out.Node = projectNode(obj)
	case domain.KindNamespace:
		out.NamespaceInfo = projectNamespace(obj)
	case domain.KindEvent:
		out.Event = ProjectEventSummary(obj, scope, &withheld)
	}

	out.WithheldRefs = withheld.sorted()
	return out
}

var statusValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.:/()-]{0,63}$`)

func enumStatus(status string) string {
	s := strings.TrimSpace(status)
	if s == "" {
		return "unknown"
	}
	if !statusValue.MatchString(s) {
		return RedactedValue
	}
	return s
}

func containerState(cm map[string]any) (state, reason string) {
	for _, key := range []string{"running", "waiting", "terminated"} {
		if _, found, _ := unstructured.NestedMap(cm, "state", key); found {
			state = key
			if key == "waiting" || key == "terminated" {
				reason, _, _ = unstructured.NestedString(cm, "state", key, "reason")
			}
			return state, reason
		}
	}
	return "unknown", ""
}

// ContainsSyntheticCredential reports obvious secret patterns in a marshalled payload.
func ContainsSyntheticCredential(body string) bool {
	markers := []string{
		"BEGIN RSA PRIVATE KEY",
		"BEGIN CERTIFICATE",
		"aws_secret_access_key",
		"eyJhbGci", // jwt-like
		"kubeconfig",
		"client-key-data",
	}
	for _, m := range markers {
		if len(body) > 0 && containsFold(body, m) {
			return true
		}
	}
	return false
}

func containsFold(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}
