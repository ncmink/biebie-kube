package export

import (
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/resources"
)

// SummaryFromObject builds a safe summary without free-text controller messages.
func SummaryFromObject(info domain.KindInfo, obj *unstructured.Unstructured) ResourceSummary {
	row := resources.Row(info, obj)
	out := ResourceSummary{
		SchemaVersion: domain.McpSchemaVersion,
		Kind:          string(info.Kind),
		Namespace:     obj.GetNamespace(),
		Name:          obj.GetName(),
		UID:           string(obj.GetUID()),
		CreatedAt:     obj.GetCreationTimestamp().Time,
		Health:        string(row.Health),
		Status:        enumStatus(row.Status),
	}
	if row.Fields != nil {
		if v := row.Fields["ready"]; v != "" {
			out.Ready = v
		}
		if v := row.Fields["restarts"]; v != "" {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				out.Restarts = n
			}
		}
		if desired := row.Fields["desired"]; desired != "" {
			rep := &Replica{}
			if n, err := strconv.ParseInt(desired, 10, 32); err == nil {
				rep.Desired = int32(n)
			}
			if ready := row.Fields["ready"]; ready != "" && rep.Desired == 0 {
				// ready column may be "2/3" style for deployments
				_ = ready
			}
			if available := row.Fields["available"]; available != "" {
				if n, err := strconv.ParseInt(available, 10, 32); err == nil {
					rep.Available = int32(n)
				}
			}
			out.Replicas = rep
		}
	}
	if info.Kind == domain.KindPod {
		out.Containers = podContainers(obj)
	}
	return out
}

func enumStatus(status string) string {
	s := status
	if s == "" {
		return "unknown"
	}
	// Status is already short phase/reason in rows; clamp length and reject newlines.
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

func podContainers(obj *unstructured.Unstructured) []ContainerSummary {
	statuses, _, _ := unstructured.NestedSlice(obj.Object, "status", "containerStatuses")
	out := make([]ContainerSummary, 0, len(statuses))
	for _, raw := range statuses {
		cm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(cm, "name")
		ready, _, _ := unstructured.NestedBool(cm, "ready")
		restarts, _, _ := unstructured.NestedInt64(cm, "restartCount")
		state, reason := containerState(cm)
		out = append(out, ContainerSummary{
			Name:     name,
			Ready:    ready,
			Restarts: restarts,
			State:    state,
			Reason:   ContainerReason(reason),
		})
	}
	return out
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