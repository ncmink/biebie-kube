package export

import (
	"encoding/json"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
)

func TestNormalEventReasonCannotBecomeWarning(t *testing.T) {
	event, ok := EventFromRow(domain.EventRow{
		UID: "event-1", Type: "Normal", Reason: "FailedSomething",
		Object: "", Namespace: "team-a",
	}, ProjectionScope{}, "core/v1")
	if !ok {
		t.Fatal("event was unexpectedly omitted")
	}
	if event.EventType != "Normal" || event.OperationalSeverity != "info" {
		t.Fatalf("event = %+v", event)
	}
}

func TestBackOffEventsKeepTypeAndDoNotClaimActiveFailure(t *testing.T) {
	for _, tc := range []struct{ typ, severity string }{
		{"Normal", "info"},
		{"Warning", "warning"},
	} {
		event, ok := EventFromRow(domain.EventRow{
			UID: "event-backoff", Type: tc.typ, Reason: "BackOff", Namespace: "team-a",
		}, ProjectionScope{}, "core/v1")
		if !ok {
			t.Fatal("event was unexpectedly omitted")
		}
		if event.EventType != tc.typ || event.OperationalSeverity != tc.severity ||
			event.ActiveFailure != "not_established" {
			t.Fatalf("%s BackOff = %+v", tc.typ, event)
		}
	}
	event, _ := EventFromRow(domain.EventRow{
		UID: "event-warn", Type: "Warning", Reason: "FailedMount", Namespace: "team-a",
	}, ProjectionScope{}, "core/v1")
	if event.OperationalSeverity != "warning" || event.ActiveFailure != "" {
		t.Fatalf("warning event = %+v", event)
	}
}

func TestContainerTerminationCategoriesExitCodesAndTimestamps(t *testing.T) {
	info, _ := domain.Lookup(domain.KindPod)
	status := func(name string, state, last map[string]any) map[string]any {
		out := map[string]any{"name": name, "restartCount": int64(4000), "state": state}
		if last != nil {
			out["lastState"] = map[string]any{"terminated": last}
		}
		return out
	}
	term := func(reason string, code int64) map[string]any {
		m := map[string]any{"exitCode": code, "finishedAt": "2026-11-28T08:00:00Z", "message": "PRIVATE-TERMINATION-MESSAGE"}
		if reason != "" {
			m["reason"] = reason
		}
		return m
	}
	statuses := []any{
		status("oom", map[string]any{"terminated": term("OOMKilled", 137)}, nil),
		status("err", map[string]any{"terminated": term("Error", 1)}, nil),
		status("done", map[string]any{"terminated": term("Completed", 0)}, nil),
		status("noreason", map[string]any{"running": map[string]any{}}, term("", 2)),
		status("odd", map[string]any{"running": map[string]any{}}, term("SomeVendorReason with free text", 3)),
		status("generic137", map[string]any{"running": map[string]any{}}, term("Error", 137)),
	}
	var specs []any
	for _, s := range statuses {
		specs = append(specs, map[string]any{"name": s.(map[string]any)["name"], "image": "app:1"})
	}
	pod := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{"name": "p", "namespace": "team-a"},
		"spec":     map[string]any{"containers": specs},
		"status":   map[string]any{"phase": "Running", "containerStatuses": statuses},
	}}
	out := SummaryFromObjectScoped(info, pod, ProjectionScope{})
	byName := map[string]ContainerSummary{}
	for _, c := range out.Containers {
		byName[c.Name] = c
	}
	check := func(name, reason string, code int32, last bool) {
		t.Helper()
		c := byName[name]
		gotReason, gotCode, gotAt := c.Reason, c.ExitCode, c.FinishedAt
		if last {
			gotReason, gotCode, gotAt = c.LastTerminationReason, c.LastExitCode, c.LastFinishedAt
		}
		if gotReason != reason || gotCode == nil || *gotCode != code || gotAt == nil {
			t.Fatalf("%s = %+v", name, c)
		}
	}
	check("oom", "oom_killed", 137, false)
	check("err", "error", 1, false)
	check("done", "completed", 0, false)
	check("noreason", "unknown", 2, true)
	check("odd", "other", 3, true)
	// Exit 137 with a reported reason of Error stays Error: OOMKilled is never
	// inferred from an exit code or a restart count.
	check("generic137", "error", 137, true)

	raw, _ := json.Marshal(out)
	for _, leak := range []string{"PRIVATE-TERMINATION-MESSAGE", "SomeVendorReason", "free text"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("termination projection leaked %q", leak)
		}
	}
}

func TestUnknownEventTypeDoesNotInferSeverityFromReason(t *testing.T) {
	event, ok := EventFromRow(domain.EventRow{
		UID: "event-2", Type: "Audit", Reason: "OOMKilled",
		Object: "", Namespace: "team-a",
	}, ProjectionScope{}, "core/v1")
	if !ok {
		t.Fatal("event was unexpectedly omitted")
	}
	if event.EventType != "" || event.OperationalSeverity != "unknown" {
		t.Fatalf("event = %+v", event)
	}
}
