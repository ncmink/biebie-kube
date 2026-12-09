package resources

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"biebie-kube/internal/domain"
)

const (
	maxPodsForCapacityAcct   = 5000
	maxWarningsPerNamespace  = 100
)

// ListNodes returns cluster nodes or an error when the API call fails.
func (s *Service) ListNodes(ctx context.Context, clusterID string) ([]corev1.Node, error) {
	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return nil, err
	}
	list, err := client.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{Limit: 500})
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	return list.Items, nil
}

// ListPodsClusterAccounting lists pods for scheduler accounting with a hard cap.
func (s *Service) ListPodsClusterAccounting(ctx context.Context, clusterID string) ([]corev1.Pod, bool, error) {
	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return nil, false, err
	}
	var out []corev1.Pod
	continueToken := ""
	complete := true
	for len(out) < maxPodsForCapacityAcct {
		remaining := int64(maxPodsForCapacityAcct - len(out))
		list, err := client.Clientset.CoreV1().Pods("").List(ctx, metav1.ListOptions{
			Limit:    remaining,
			Continue: continueToken,
		})
		if err != nil {
			return nil, false, fmt.Errorf("list pods: %w", err)
		}
		out = append(out, list.Items...)
		continueToken = list.Continue
		if continueToken == "" {
			break
		}
		if len(out) >= maxPodsForCapacityAcct {
			complete = false
			break
		}
	}
	return out, complete, nil
}

// ListPodsInNamespaces lists pods only in the given namespaces (for grant-scoped summary).
func (s *Service) ListPodsInNamespaces(ctx context.Context, clusterID string, namespaces []string) ([]corev1.Pod, error) {
	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return nil, err
	}
	var out []corev1.Pod
	for _, ns := range namespaces {
		list, err := client.Clientset.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{Limit: 500})
		if err != nil {
			return nil, fmt.Errorf("list pods in %s: %w", ns, err)
		}
		out = append(out, list.Items...)
	}
	return out, nil
}

// WarningCountScoped counts Warning events in namespaces without exporting bodies.
// Only events whose involved object kind passes allowInvolved are counted.
func (s *Service) WarningCountScoped(
	ctx context.Context,
	clusterID string,
	namespaces []string,
	allowInvolved func(kind string, ns string) bool,
) (int, bool, error) {
	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return 0, false, err
	}
	if len(namespaces) == 1 && namespaces[0] == domain.AllNamespaces {
		list, err := client.Clientset.CoreV1().Events(metav1.NamespaceAll).List(ctx, metav1.ListOptions{
			FieldSelector: "type=Warning",
			Limit:         maxWarningsPerNamespace,
		})
		if err != nil {
			return 0, false, fmt.Errorf("list events: %w", err)
		}
		if list.Continue != "" {
			return 0, false, nil
		}
		total := 0
		for _, ev := range list.Items {
			if ev.InvolvedObject.Kind == "Secret" {
				continue
			}
			if !allowInvolved(ev.InvolvedObject.Kind, ev.InvolvedObject.Namespace) {
				continue
			}
			total++
		}
		return total, true, nil
	}
	total := 0
	for _, ns := range namespaces {
		list, err := client.Clientset.CoreV1().Events(ns).List(ctx, metav1.ListOptions{
			FieldSelector: "type=Warning",
			Limit:         maxWarningsPerNamespace,
		})
		if err != nil {
			return 0, false, fmt.Errorf("list events in %s: %w", ns, err)
		}
		if list.Continue != "" {
			return total, false, nil
		}
		for _, ev := range list.Items {
			if ev.InvolvedObject.Kind == "Secret" {
				continue
			}
			if !allowInvolved(ev.InvolvedObject.Kind, ev.InvolvedObject.Namespace) {
				continue
			}
			total++
		}
	}
	return total, true, nil
}

// HealthCounts aggregates health categories for unstructured objects.
type HealthCounts struct {
	Total        int `json:"total"`
	Healthy      int `json:"healthy"`
	Progressing  int `json:"progressing"`
	Warning      int `json:"warning"`
	Critical     int `json:"critical"`
	Unknown      int `json:"unknown"`
	Truncated    bool `json:"truncated,omitempty"`
}

// CountHealthRows aggregates health categories for export rollups.
func CountHealthRows(rows []domain.ResourceRow) HealthCounts {
	var c HealthCounts
	c.Total = len(rows)
	for _, r := range rows {
		switch r.Health {
		case domain.HealthHealthy:
			c.Healthy++
		case domain.HealthProgress:
			c.Progressing++
		case domain.HealthWarning:
			c.Warning++
		case domain.HealthCritical:
			c.Critical++
		default:
			c.Unknown++
		}
	}
	return c
}