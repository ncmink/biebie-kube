package resources

import (
	"context"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/fields"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"biebie-kube/internal/domain"
)

const eventsInvolvedLimit = 500

// EventsForRef lists events involving one object using server-side name filter and
// client-side kind / UID verification.
func (s *Service) EventsForRef(
	ctx context.Context,
	clusterID string,
	ref domain.ResourceRef,
	expectedUID string,
	warningsOnly bool,
) ([]domain.EventRow, error) {
	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return nil, err
	}

	ns := ref.Namespace
	if ref.Kind == domain.KindNode {
		ns = metav1.NamespaceAll
	}

	fieldParts := []string{"involvedObject.name=" + ref.Name}
	if ref.Kind == domain.KindNode {
		fieldParts = append(fieldParts, "involvedObject.kind=Node")
	}
	options := metav1.ListOptions{
		FieldSelector: strings.Join(fieldParts, ","),
		Limit:         eventsInvolvedLimit,
	}

	var list *corev1.EventList
	if ref.Kind == domain.KindNode {
		list, err = client.Clientset.CoreV1().Events(ns).List(ctx, options)
	} else if ns == "" {
		return nil, fmt.Errorf("namespace required")
	} else {
		list, err = client.Clientset.CoreV1().Events(ns).List(ctx, options)
	}
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}

	wantKind := strings.TrimSuffix(string(ref.Kind), "s")
	if ref.Kind == domain.KindIngress {
		wantKind = "Ingress"
	}
	out := make([]domain.EventRow, 0, len(list.Items))
	for _, event := range list.Items {
		if warningsOnly && event.Type != corev1.EventTypeWarning {
			continue
		}
		inv := event.InvolvedObject
		if strings.EqualFold(inv.Kind, "secret") {
			continue
		}
		if !kindMatchesRef(inv.Kind, ref.Kind, wantKind) {
			continue
		}
		if expectedUID != "" && string(inv.UID) != "" && string(inv.UID) != expectedUID {
			continue
		}
		out = append(out, eventRow(event))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	return out, nil
}

func kindMatchesRef(involvedKind string, refKind domain.Kind, wantKind string) bool {
	ik := strings.ToLower(strings.TrimSpace(involvedKind))
	switch refKind {
	case domain.KindPod:
		return ik == "pod"
	case domain.KindDeployment:
		return ik == "deployment"
	case domain.KindReplicaSet:
		return ik == "replicaset"
	case domain.KindStatefulSet:
		return ik == "statefulset"
	case domain.KindDaemonSet:
		return ik == "daemonset"
	case domain.KindJob:
		return ik == "job"
	case domain.KindCronJob:
		return ik == "cronjob"
	case domain.KindNode:
		return ik == "node"
	case domain.KindService:
		return ik == "service"
	default:
		return strings.EqualFold(involvedKind, wantKind)
	}
}

// NodeEventsFieldSelector is exposed for tests verifying server-side filters.
func NodeEventsFieldSelector(nodeName string) fields.Selector {
	return fields.AndSelectors(
		fields.OneTermEqualSelector("involvedObject.kind", "Node"),
		fields.OneTermEqualSelector("involvedObject.name", nodeName),
	)
}