package certhealth

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/client-go/kubernetes"

	"biebie-kube/internal/domain"
)

// ReasonCertificateExpirationWarning is recorded on a Node by the RKE2 and
// k3s supervisors when a certificate on it is inside the renewal window.
const ReasonCertificateExpirationWarning = "CertificateExpirationWarning"

// eventFreshness bounds how long an event still describes the node. Events
// are garbage-collected after an hour by default, so an older one means the
// cluster keeps them longer and the supervisor stopped repeating it.
const eventFreshness = 24 * time.Hour

// NodeExpirationEvent is one CertificateExpirationWarning for one node.
type NodeExpirationEvent struct {
	Node     string
	Message  string
	Observed time.Time
	Files    []CertCheckFile
}

func collectExpirationEvents(ctx context.Context, cs kubernetes.Interface) ([]NodeExpirationEvent, *domain.IncidentIssue) {
	list, err := cs.CoreV1().Events(metav1.NamespaceAll).List(ctx, metav1.ListOptions{
		FieldSelector: fields.OneTermEqualSelector("reason", ReasonCertificateExpirationWarning).String(),
	})
	if err != nil {
		return nil, &domain.IncidentIssue{
			Scope:   "events",
			Code:    issueCode(err),
			Message: fmt.Sprintf("could not list %s events: %v", ReasonCertificateExpirationWarning, err),
		}
	}
	return ExpirationEventsFrom(list.Items), nil
}

// ExpirationEventsFrom keeps the newest warning per node.
func ExpirationEventsFrom(events []corev1.Event) []NodeExpirationEvent {
	newest := map[string]NodeExpirationEvent{}
	for _, ev := range events {
		if ev.Reason != ReasonCertificateExpirationWarning || ev.InvolvedObject.Kind != "Node" {
			continue
		}
		observed := eventTime(ev)
		cur, ok := newest[ev.InvolvedObject.Name]
		if ok && !observed.After(cur.Observed) {
			continue
		}
		newest[ev.InvolvedObject.Name] = NodeExpirationEvent{
			Node:     ev.InvolvedObject.Name,
			Message:  ev.Message,
			Observed: observed,
			Files:    ParseRancherCertificateCheck(strings.ReplaceAll(ev.Message, ", ", "\n")),
		}
	}
	out := make([]NodeExpirationEvent, 0, len(newest))
	for _, e := range newest {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node < out[j].Node })
	return out
}

func eventTime(ev corev1.Event) time.Time {
	switch {
	case ev.Series != nil && !ev.Series.LastObservedTime.IsZero():
		return ev.Series.LastObservedTime.UTC()
	case !ev.LastTimestamp.IsZero():
		return ev.LastTimestamp.UTC()
	case !ev.EventTime.IsZero():
		return ev.EventTime.UTC()
	}
	return ev.CreationTimestamp.UTC()
}

// eventRecords turns one warning into certificate records attributed to the
// node the event was recorded on.
func eventRecords(ev NodeExpirationEvent, clusterID string, now time.Time, thresholds domain.CertThresholds) []domain.CertRecord {
	fresh := domain.FreshnessFresh
	if now.Sub(ev.Observed) > eventFreshness {
		fresh = domain.FreshnessStale
	}
	var out []domain.CertRecord
	for _, f := range ev.Files {
		rec := fileRecord(f, clusterID, ev.Node, now, thresholds)
		rec.Source = domain.CertSourceEvent
		rec.CollectedAt = ev.Observed
		rec.Freshness = fresh
		rec.Provenance = fmt.Sprintf("Event %s on node %s", ReasonCertificateExpirationWarning, ev.Node)
		if fresh == domain.FreshnessStale {
			markStale(&rec, "the expiration event is older than a day")
		}
		out = append(out, rec)
	}
	return out
}
