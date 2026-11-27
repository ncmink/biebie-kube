package export

import (
	"strings"

	"biebie-kube/internal/domain"
)

// ExplainFromReport projects an IncidentReport into MCP-safe fields.
func ExplainFromReport(report domain.IncidentReport) ExplainPayload {
	out := ExplainPayload{
		SchemaVersion: domain.McpSchemaVersion,
		ReportID:      report.ReportID,
		ClusterID:     report.ClusterID,
		SessionEpoch:  report.SessionEpoch,
		Subject: SubjectRef{
			Kind:      string(report.RootRef.Kind),
			Namespace: report.RootRef.Namespace,
			Name:      report.RootRef.Name,
			UID:       report.RootUID,
		},
		CollectedAt: report.CollectedAt,
		Coverage: Coverage{
			State:   string(report.Coverage.State),
			Scopes:  append([]string(nil), report.Coverage.Scopes...),
			Missing: append([]string(nil), report.Coverage.Missing...),
		},
	}
	for _, f := range report.Findings {
		out.Findings = append(out.Findings, Finding{
			RuleID:          f.RuleID,
			Severity:        string(f.Severity),
			ConfidenceClass: string(f.ConfidenceClass),
			Facts:           clampFacts(f.ObservedFacts),
			EvidenceRefs:    append([]string(nil), f.EvidenceIDs...),
			NextSteps:       nextStepCodes(f.NextSteps),
		})
	}
	for _, iss := range report.Issues {
		out.Issues = append(out.Issues, Issue{
			Scope: iss.Scope,
			Code:  iss.Code,
		})
	}
	return out
}

func clampFacts(facts []string) []string {
	out := make([]string, 0, len(facts))
	for _, f := range facts {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if len(f) > 120 {
			f = f[:119] + "…"
		}
		out = append(out, f)
	}
	return out
}

func nextStepCodes(steps []string) []string {
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		// Map known UI phrases to stable ids; unknown steps are omitted from MCP.
		switch {
		case strings.Contains(strings.ToLower(s), "previous"):
			out = append(out, "inspect_previous_logs")
		case strings.Contains(strings.ToLower(s), "event"):
			out = append(out, "request_events_access")
		case strings.Contains(strings.ToLower(s), "limit"):
			out = append(out, "review_resource_limits")
		default:
			out = append(out, "other")
		}
	}
	return out
}