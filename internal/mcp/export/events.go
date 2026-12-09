package export

import (
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
)

// EventSummaryDetails is the safe MCP projection for core/events.
type EventSummaryDetails struct {
	EventType      string        `json:"eventType,omitempty"`
	Reason         string        `json:"reason,omitempty"`
	ReasonCode     string        `json:"reasonCode,omitempty"`
	Count          int32         `json:"count,omitempty"`
	FirstSeen      time.Time     `json:"firstSeen,omitempty"`
	LastSeen       time.Time     `json:"lastSeen,omitempty"`
	InvolvedObject *ResourceLink `json:"involvedObject,omitempty"`
}

// ExportEvent is one timeline row for get_resource_events.
type ExportEvent struct {
	UID            string        `json:"uid"`
	EventType      string        `json:"eventType,omitempty"`
	Reason         string        `json:"reason,omitempty"`
	ReasonCode     string        `json:"reasonCode,omitempty"`
	Count          int32         `json:"count,omitempty"`
	FirstSeen      time.Time     `json:"firstSeen,omitempty"`
	LastSeen       time.Time     `json:"lastSeen,omitempty"`
	InvolvedObject *ResourceLink `json:"involvedObject,omitempty"`
	Provenance     string        `json:"provenance,omitempty"`
	// OperationalSeverity is derived from EventType alone.
	OperationalSeverity string `json:"operationalSeverity,omitempty"`
	// ActiveFailure is "not_established" for back-off reasons: a back-off
	// records a retry delay, and kubelet emits it as Normal for image pulls
	// and Warning for restarts. Only current container state establishes an
	// active failure.
	ActiveFailure string `json:"activeFailure,omitempty"`
}

// EventsResult is the get_resource_events payload.
type EventsResult struct {
	SchemaVersion string           `json:"schemaVersion"`
	ClusterID     string           `json:"clusterId"`
	Subject       SubjectRef       `json:"subject"`
	Items         []ExportEvent    `json:"items"`
	Coverage      CoverageEnvelope `json:"coverage"`
	ObservedAt    time.Time        `json:"observedAt"`
	// EventCollection is what Coverage describes: the Events the API server
	// currently retains for this subject. A complete, empty collection is a
	// valid answer and says nothing about failures before retention.
	EventCollection string `json:"eventCollection"`
	// HistoricalCoverage stays "unknown": Biebie cannot observe the cluster's
	// Event TTL or what was garbage-collected before this call.
	HistoricalCoverage string `json:"historicalCoverage"`
	RetentionKnown     bool   `json:"retentionKnown"`
	// SubjectIdentity is "uid_verified" when the caller's expectedUid matched,
	// "resolved" when the subject's UID was read, and "unresolved" otherwise.
	SubjectIdentity string `json:"subjectIdentity"`
}

// CoverageEnvelope is shared coverage metadata for OI-03 tools.
type CoverageEnvelope struct {
	State    string              `json:"state"`
	Withheld []CoverageWithheld  `json:"withheld,omitempty"`
	Limits   *CoverageLimitsNote `json:"limits,omitempty"`
}

type CoverageWithheld struct {
	Scope string `json:"scope"`
	Code  string `json:"code"`
}

type CoverageLimitsNote struct {
	MaxItems       int `json:"maxItems,omitempty"`
	MaxResultBytes int `json:"maxResultBytes,omitempty"`
}

// ProjectEventSummary builds a list/get summary without raw message bodies.
func ProjectEventSummary(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) *EventSummaryDetails {
	evType := strings.TrimSpace(firstString(obj, "type"))
	if evType != "Normal" && evType != "Warning" {
		evType = ""
	}
	rawReason, _, _ := unstructured.NestedString(obj.Object, "reason")
	reason := cleanEventReason(rawReason)
	details := &EventSummaryDetails{
		EventType:  evType,
		Reason:     reason,
		ReasonCode: EventReason(reason),
		Count:      int32(firstInt64(obj, "count")),
		FirstSeen:  eventTimestamp(obj, "firstTimestamp", "series", "firstObservedTime"),
		LastSeen:   eventLastSeen(obj),
	}
	if link := involvedObjectLink(obj, scope, withheld); link != nil {
		details.InvolvedObject = link
	}
	return details
}

// EventFromRow converts an internal row after server-side filtering.
func EventFromRow(row domain.EventRow, scope ProjectionScope, provenance string) (ExportEvent, bool) {
	if strings.EqualFold(strings.TrimSpace(strings.Split(row.Object, "/")[0]), "secret") {
		return ExportEvent{}, false
	}
	evType := strings.TrimSpace(row.Type)
	if evType != "Normal" && evType != "Warning" {
		evType = ""
	}
	reason := cleanEventReason(row.Reason)
	if reason == "" && evType == "" {
		return ExportEvent{}, false
	}
	out := ExportEvent{
		UID:                 cleanObjectName(row.UID),
		EventType:           evType,
		Reason:              reason,
		ReasonCode:          EventReason(reason),
		Count:               row.Count,
		FirstSeen:           row.FirstSeen.UTC(),
		LastSeen:            row.LastSeen.UTC(),
		Provenance:          provenance,
		OperationalSeverity: eventSeverity(evType),
	}
	if strings.Contains(strings.ToLower(reason), "backoff") {
		out.ActiveFailure = "not_established"
	}
	if parts := strings.SplitN(row.Object, "/", 2); len(parts) == 2 {
		kindName := parts[0]
		name := parts[1]
		if id, ok := resolveInvolvedKind(kindName); ok {
			ns := row.Namespace
			if scope.AllowKind(id, ns) {
				info, _ := domain.Lookup(id)
				out.InvolvedObject = &ResourceLink{
					Kind:      string(id),
					APIGroup:  info.Group,
					Namespace: cleanObjectName(ns),
					Name:      cleanObjectName(name),
				}
			}
		}
	}
	return out, true
}

func eventSeverity(eventType string) string {
	switch eventType {
	case "Warning":
		return "warning"
	case "Normal":
		return "info"
	default:
		return "unknown"
	}
}

func cleanEventReason(raw string) string {
	r := strings.TrimSpace(raw)
	if r == "" {
		return ""
	}
	return cleanEnum(r)
}

func involvedObjectLink(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) *ResourceLink {
	inv, ok, _ := unstructured.NestedMap(obj.Object, "involvedObject")
	if !ok || len(inv) == 0 {
		return nil
	}
	kindName, _, _ := unstructured.NestedString(inv, "kind")
	if strings.EqualFold(kindName, "secret") {
		return nil
	}
	name, _, _ := unstructured.NestedString(inv, "name")
	ns, _, _ := unstructured.NestedString(inv, "namespace")
	id, ok := resolveInvolvedKind(kindName)
	if !ok {
		return nil
	}
	if !scope.AllowKind(id, ns) {
		if withheld != nil {
			withheld.add("involvedObject")
		}
		return nil
	}
	info, _ := domain.Lookup(id)
	return &ResourceLink{
		Kind:      string(id),
		APIGroup:  info.Group,
		Namespace: cleanObjectName(ns),
		Name:      cleanObjectName(name),
	}
}

func resolveInvolvedKind(kindName string) (domain.Kind, bool) {
	switch strings.ToLower(strings.TrimSpace(kindName)) {
	case "pod", "pods":
		return domain.KindPod, true
	case "deployment", "deployments":
		return domain.KindDeployment, true
	case "replicaset", "replicasets":
		return domain.KindReplicaSet, true
	case "statefulset", "statefulsets":
		return domain.KindStatefulSet, true
	case "daemonset", "daemonsets":
		return domain.KindDaemonSet, true
	case "job", "jobs":
		return domain.KindJob, true
	case "cronjob", "cronjobs":
		return domain.KindCronJob, true
	case "node", "nodes":
		return domain.KindNode, true
	case "service", "services":
		return domain.KindService, true
	default:
		return "", false
	}
}

func parseEventAPIVersion(apiVersion string) (group, version string, ok bool) {
	apiVersion = strings.TrimSpace(apiVersion)
	if apiVersion == "" {
		return "", "", false
	}
	if !strings.Contains(apiVersion, "/") {
		return "", apiVersion, true
	}
	parts := strings.SplitN(apiVersion, "/", 2)
	if parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func eventTimestamp(obj *unstructured.Unstructured, paths ...string) time.Time {
	for _, p := range paths {
		if ts, ok := nestedTime(obj.Object, p); ok {
			return ts
		}
	}
	return time.Time{}
}

func eventLastSeen(obj *unstructured.Unstructured) time.Time {
	if ts, ok := nestedTime(obj.Object, "lastTimestamp"); ok {
		return ts
	}
	if ts, ok := nestedTime(obj.Object, "eventTime"); ok {
		return ts
	}
	if ts, ok := nestedTime(obj.Object, "series.lastObservedTime"); ok {
		return ts
	}
	return eventTimestamp(obj, "firstTimestamp")
}

func nestedTime(obj map[string]any, path string) (time.Time, bool) {
	parts := strings.Split(path, ".")
	var cur any = obj
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return time.Time{}, false
		}
		cur, ok = m[p]
		if !ok {
			return time.Time{}, false
		}
	}
	m, ok := cur.(map[string]any)
	if !ok {
		return time.Time{}, false
	}
	sec, okSec := m["seconds"].(int64)
	if !okSec {
		if f, ok := m["seconds"].(float64); ok {
			sec = int64(f)
		}
	}
	nsec, _ := m["nanos"].(int64)
	if nsec == 0 {
		if f, ok := m["nanos"].(float64); ok {
			nsec = int64(f)
		}
	}
	if sec == 0 && nsec == 0 {
		return time.Time{}, false
	}
	return time.Unix(sec, nsec).UTC(), true
}

func firstString(obj *unstructured.Unstructured, field string) string {
	v, _, _ := unstructured.NestedString(obj.Object, field)
	return v
}

func firstInt64(obj *unstructured.Unstructured, field string) int64 {
	v, ok, _ := unstructured.NestedInt64(obj.Object, field)
	if ok {
		return v
	}
	return 0
}
