package export

import (
	"regexp"
	"strings"
	"time"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/incident"
)

// RedactedValue replaces a cluster-derived value that failed validation.
const RedactedValue = "[redacted]"

var (
	nameValue     = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
	enumValue     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.:-]{0,63}$`)
	intValue      = regexp.MustCompile(`^-?[0-9]{1,19}$`)
	boolValue     = regexp.MustCompile(`^(true|false)$`)
	imageValue    = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:@-]{0,254}$`)
	resourceValue = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?/[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)
	evidenceIDRef = regexp.MustCompile(`^(condition|container|event)\.[A-Za-z0-9._-]{1,253}$`)
)

// factValidators is the positive allowlist of exportable fact codes. A code
// missing here is dropped; a value that fails its validator is redacted.
var factValidators = map[string]func(string) bool{
	incident.FactContainer:         nameValue.MatchString,
	incident.FactContainerState:    enumValue.MatchString,
	incident.FactRestartCount:      intValue.MatchString,
	incident.FactExitCode:          intValue.MatchString,
	incident.FactTerminationReason: enumValue.MatchString,
	incident.FactImage:             imageValue.MatchString,
	incident.FactConditionType:     enumValue.MatchString,
	incident.FactConditionStatus:   enumValue.MatchString,
	incident.FactConditionReason:   enumValue.MatchString,
	incident.FactEventReason:       enumValue.MatchString,
	incident.FactPod:               nameValue.MatchString,
	incident.FactPodPhase:          enumValue.MatchString,
	incident.FactPodsUsed:          intValue.MatchString,
	incident.FactMaxPods:           intValue.MatchString,
	incident.FactNode:              nameValue.MatchString,
	incident.FactNodeReady:         boolValue.MatchString,
	incident.FactNetworkAgent:      nameValue.MatchString,
	incident.FactAllocationFailure: boolValue.MatchString,
	incident.FactGPUResource:       resourceValue.MatchString,
	incident.FactGPURequested:      intValue.MatchString,
	incident.FactGPUAllocatable:    intValue.MatchString,
	incident.FactCertNotAfter:      validRFC3339,
	incident.FactCSR:               nameValue.MatchString,
	incident.FactCSRState:          enumValue.MatchString,
}

func validRFC3339(v string) bool {
	_, err := time.Parse(time.RFC3339, v)
	return err == nil
}

// ExplainFromReport projects an IncidentReport into MCP-safe fields. Only
// structured facts with allowlisted codes leave the desktop; summaries,
// explanations and quoted cluster messages never do.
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
			State:     string(report.Coverage.State),
			Freshness: freshness(report),
			Scopes:    append([]string(nil), report.Coverage.Scopes...),
			Missing:   append([]string(nil), report.Coverage.Missing...),
			Withheld:  append([]string(nil), report.Coverage.Withheld...),
		},
		RootCause: rootCause(report),
		Findings:  []Finding{},
	}
	for _, src := range report.Coverage.Sources {
		out.Coverage.Sources = append(out.Coverage.Sources, SourceCoverage{
			Source:       src.Source,
			Availability: string(src.Availability),
			ObservedAt:   src.ObservedAt,
		})
	}
	eventsWithheld := false
	for _, scope := range report.Coverage.Withheld {
		if scope == "Events" || scope == "Pod events" {
			eventsWithheld = true
		}
	}
	for _, f := range report.Findings {
		facts, redacted := exportFacts(f.Facts)
		out.Findings = append(out.Findings, Finding{
			RuleID:          f.RuleID,
			Severity:        string(f.Severity),
			ConfidenceClass: string(f.ConfidenceClass),
			Facts:           facts,
			EvidenceRefs:    exportEvidenceRefs(f.EvidenceIDs),
			NextSteps:       nextStepCodes(f.NextSteps, eventsWithheld),
			Redacted:        redacted,
			FreeTextOmitted: f.Explanation != "" || len(f.ObservedFacts) > 0,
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

func exportFacts(in []domain.IncidentFact) ([]Fact, bool) {
	out := make([]Fact, 0, len(in))
	redacted := false
	for _, f := range in {
		validate, ok := factValidators[f.Code]
		if !ok {
			redacted = true
			continue
		}
		value := strings.TrimSpace(f.Value)
		if value == "" {
			continue
		}
		if !validate(value) {
			value = RedactedValue
			redacted = true
		}
		out = append(out, Fact{Code: f.Code, Value: value})
	}
	return out, redacted
}

func exportEvidenceRefs(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if evidenceIDRef.MatchString(id) {
			out = append(out, id)
		}
	}
	return out
}

// rootCause states whether the findings name a cause. Missing or withheld
// evidence is never reported as healthy.
func rootCause(report domain.IncidentReport) string {
	for _, f := range report.Findings {
		if f.ConfidenceClass == domain.IncidentConfidenceConfirmed || f.ConfidenceClass == domain.IncidentConfidenceSupported {
			return "identified"
		}
	}
	// Complete coverage with no matching rule is still not a health verdict.
	if report.Coverage.State == domain.CoverageComplete && len(report.Findings) == 0 {
		return "no_rule_matched"
	}
	return "unknown"
}

func freshness(report domain.IncidentReport) string {
	if report.CollectedAt.IsZero() || report.Coverage.State == domain.CoverageUnknown {
		return "unknown"
	}
	if time.Since(report.CollectedAt) > 5*time.Minute {
		return "stale"
	}
	return "fresh"
}

// nextStepCodes asks for Events access only when the grant withheld Events;
// otherwise an Events step means reading Events the caller can already see.
func nextStepCodes(steps []string, eventsWithheld bool) []string {
	out := make([]string, 0, len(steps))
	seen := map[string]bool{}
	for _, s := range steps {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			continue
		}
		// Map known UI phrases to stable ids; unknown steps become "other".
		code := "other"
		switch {
		case strings.Contains(s, "previous"):
			code = "inspect_previous_logs"
		case strings.Contains(s, "event") && eventsWithheld:
			code = "request_events_access"
		case strings.Contains(s, "event"):
			code = "review_warning_events"
		case strings.Contains(s, "limit"):
			code = "review_resource_limits"
		}
		if !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	return out
}
