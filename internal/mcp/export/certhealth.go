package export

import (
	"strings"
	"time"

	"biebie-kube/internal/domain"
)

// CertHealthOptions controls node identity and optional node filtering.
type CertHealthOptions struct {
	ExposeNodeIdentity bool
	NodeFilter         string
}

// CertHealthResult is the get_certificate_health MCP payload.
type CertHealthResult struct {
	SchemaVersion           string                 `json:"schemaVersion"`
	ClusterID               string                 `json:"clusterId"`
	SessionEpoch            string                 `json:"sessionEpoch,omitempty"`
	CollectedAt             time.Time              `json:"collectedAt"`
	Thresholds              domain.CertThresholds  `json:"thresholds"`
	Overall                 string                 `json:"overall"`
	WorstStatus             string                 `json:"worstStatus"`
	Dimensions              SafeCertDimensions     `json:"dimensions"`
	Provider                SafeCertProvider       `json:"provider"`
	ManagedControlPlane     bool                   `json:"managedControlPlane"`
	KubeadmCluster          bool                   `json:"kubeadmCluster"`
	ImportFreshnessDays     int                    `json:"importFreshnessDays"`
	NodeCoverage            *SafeNodeCoverage      `json:"nodeCoverage,omitempty"`
	ClusterRollupAvailable  bool                   `json:"clusterRollupAvailable"`
	NodeFilter              string                 `json:"nodeFilter,omitempty"`
	Records                 []SafeCertRecord       `json:"records,omitempty"`
	CSRs                    []SafeCSRRecord        `json:"csrs,omitempty"`
	BindingSummary          []SafeRotationBinding  `json:"bindings,omitempty"`
	Nodes                   []SafeNodeCertSummary  `json:"nodes,omitempty"`
	Checks                  []SafeCertCheck        `json:"checks,omitempty"`
	Findings                []Finding              `json:"findings,omitempty"`
	Coverage                CoverageEnvelope       `json:"coverage"`
	MissingScopes           []string               `json:"missingScopes,omitempty"`
	Issues                  []Issue                `json:"issues,omitempty"`
	Truncated               bool                   `json:"truncated,omitempty"`
	ObservationAccounting   string                 `json:"observationAccounting,omitempty"`
}

type SafeCertDimensions struct {
	Expiry    SafeDimension `json:"expiry"`
	Rotation  SafeDimension `json:"rotation"`
	Coverage  SafeDimension `json:"coverage"`
	Freshness SafeDimension `json:"freshness"`
}

type SafeDimension struct {
	State string `json:"state"`
}

type SafeCertProvider struct {
	Distribution        string `json:"distribution"`
	Detected            string `json:"detected"`
	Overridden          bool   `json:"overridden"`
	ManagedControlPlane bool   `json:"managedControlPlane"`
	RenewalWindowDays   int    `json:"renewalWindowDays,omitempty"`
}

type SafeNodeCoverage struct {
	Total         int `json:"total"`
	Checked       int `json:"checked"`
	Stale         int `json:"stale"`
	Unchecked     int `json:"unchecked"`
	NotApplicable int `json:"notApplicable"`
}

type SafeCertRecord struct {
	Type              string     `json:"type"`
	Name              string     `json:"name"`
	Node              string     `json:"node,omitempty"`
	NodeRole          string     `json:"nodeRole,omitempty"`
	NotAfter          *time.Time `json:"notAfter,omitempty"`
	DaysRemaining     *int       `json:"daysRemaining,omitempty"`
	Status            string     `json:"status"`
	Source            string     `json:"source"`
	Freshness         string     `json:"freshness"`
	Verified          bool       `json:"verified"`
	EndpointKind      string     `json:"endpointKind,omitempty"`
	ExternallyManaged *bool      `json:"externallyManaged,omitempty"`
	CollectedAt       time.Time  `json:"collectedAt"`
}

type SafeCSRRecord struct {
	Name       string    `json:"name"`
	SignerName string    `json:"signerName"`
	State      string    `json:"state"`
	CreatedAt  time.Time `json:"createdAt"`
	NodeName   string    `json:"nodeName,omitempty"`
}

type SafeRotationBinding struct {
	Present       bool `json:"present"`
	Misconfigured bool `json:"misconfigured"`
	Skipped       bool `json:"skipped"`
}

type SafeNodeCertSummary struct {
	NodeName       string            `json:"nodeName,omitempty"`
	DisplayName    string            `json:"displayName,omitempty"`
	Role           string            `json:"role,omitempty"`
	AccessState    string            `json:"accessState"`
	Coverage       string            `json:"coverage"`
	ControlPlane   string            `json:"controlPlane"`
	Rotation       SafeNodeRotation  `json:"rotation"`
	RotationConfig *SafeRotationCfg  `json:"rotationConfig,omitempty"`
}

type SafeNodeRotation struct {
	State  string `json:"state"`
	Source string `json:"source,omitempty"`
}

type SafeRotationCfg struct {
	RotateCertificates *bool `json:"rotateCertificates,omitempty"`
	ServerTLSBootstrap *bool `json:"serverTLSBootstrap,omitempty"`
}

type SafeCertCheck struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Dimension  string     `json:"dimension"`
	State      string     `json:"state"`
	ObservedAt *time.Time `json:"observedAt,omitempty"`
}

// CertHealthFromReport projects an internal certificate health report into an
// MCP-safe allowlisted payload. Free-text summaries, PEM material, credentials,
// host paths and arbitrary cluster strings never leave this function.
func CertHealthFromReport(report domain.CertHealthReport, opts CertHealthOptions) CertHealthResult {
	r := report
	filtered := strings.TrimSpace(opts.NodeFilter)
	if filtered != "" {
		r = filterCertReportByNode(r, filtered)
	}

	out := CertHealthResult{
		SchemaVersion:          domain.McpSchemaVersion,
		ClusterID:              r.ClusterID,
		SessionEpoch:           r.SessionEpoch,
		CollectedAt:            r.CollectedAt,
		Thresholds:             r.Thresholds,
		Overall:                string(r.Overall),
		WorstStatus:            string(r.WorstStatus),
		Dimensions:             safeDimensions(r.Dimensions),
		Provider:               safeProvider(r.Provider),
		ManagedControlPlane:    r.ManagedControlPlane,
		KubeadmCluster:         r.KubeadmCluster,
		ImportFreshnessDays:    r.ImportFreshnessDays,
		ClusterRollupAvailable: filtered == "",
		NodeFilter:             filtered,
		Coverage: CoverageEnvelope{
			State: string(r.Coverage.State),
		},
		ObservationAccounting: observationAccounting(r.Coverage),
	}
	if filtered == "" {
		nc := safeNodeCoverage(r.NodeCoverage)
		out.NodeCoverage = &nc
	} else if len(r.Nodes) == 1 {
		nc := safeNodeCoverage(singleNodeCoverage(r.Nodes[0]))
		out.NodeCoverage = &nc
	}

	for _, rec := range r.Records {
		out.Records = append(out.Records, safeCertRecord(rec, opts.ExposeNodeIdentity))
	}
	for _, csr := range r.CSRs {
		out.CSRs = append(out.CSRs, safeCSR(csr, opts.ExposeNodeIdentity))
	}
	for _, b := range r.Bindings {
		out.BindingSummary = append(out.BindingSummary, SafeRotationBinding{
			Present: b.Present, Misconfigured: b.Misconfigured, Skipped: b.Skipped,
		})
	}
	for _, n := range r.Nodes {
		out.Nodes = append(out.Nodes, safeNodeSummary(n, opts.ExposeNodeIdentity))
	}
	for _, c := range r.Checks {
		if check := safeCheck(c); check != nil {
			out.Checks = append(out.Checks, *check)
		}
	}
	for _, f := range r.Findings {
		facts, redacted := exportFacts(f.Facts)
		out.Findings = append(out.Findings, Finding{
			RuleID:          f.RuleID,
			Severity:        string(f.Severity),
			ConfidenceClass: string(f.ConfidenceClass),
			Facts:           facts,
			EvidenceRefs:    exportEvidenceRefs(f.EvidenceIDs),
			Redacted:        redacted,
			FreeTextOmitted: true,
		})
	}
	for _, iss := range r.Issues {
		out.Issues = append(out.Issues, Issue{Scope: iss.Scope, Code: iss.Code})
	}
	out.MissingScopes = append([]string(nil), r.Coverage.Missing...)
	return out
}

func observationAccounting(cov domain.IncidentCoverage) string {
	if cov.State == domain.CoveragePartial || len(cov.Missing) > 0 {
		return "partial"
	}
	if cov.State == domain.CoverageUnknown {
		return "unknown"
	}
	return "complete"
}

func safeDimensions(d domain.CertDimensions) SafeCertDimensions {
	return SafeCertDimensions{
		Expiry:    SafeDimension{State: string(d.Expiry.State)},
		Rotation:  SafeDimension{State: string(d.Rotation.State)},
		Coverage:  SafeDimension{State: string(d.Coverage.State)},
		Freshness: SafeDimension{State: string(d.Freshness.State)},
	}
}

func safeProvider(p domain.CertProvider) SafeCertProvider {
	return SafeCertProvider{
		Distribution:        string(p.Distribution),
		Detected:            string(p.Detected),
		Overridden:          p.Overridden,
		ManagedControlPlane: p.ManagedControlPlane,
		RenewalWindowDays:   p.RenewalWindowDays,
	}
}

func safeNodeCoverage(c domain.CertCoverageCounts) SafeNodeCoverage {
	return SafeNodeCoverage{
		Total: c.Total, Checked: c.Checked, Stale: c.Stale,
		Unchecked: c.Unchecked, NotApplicable: c.NotApplicable,
	}
}

func singleNodeCoverage(n domain.NodeCertSummary) domain.CertCoverageCounts {
	var out domain.CertCoverageCounts
	out.Total = 1
	switch n.Coverage {
	case domain.NodeCoverageChecked:
		out.Checked = 1
	case domain.NodeCoverageStale:
		out.Stale = 1
	case domain.NodeCoverageUnchecked:
		out.Unchecked = 1
	case domain.NodeCoverageNotApplicable:
		out.NotApplicable = 1
	}
	return out
}

func safeCertRecord(rec domain.CertRecord, exposeNode bool) SafeCertRecord {
	out := SafeCertRecord{
		Type: string(rec.Type), Name: safeName(rec.Name),
		NotAfter: rec.NotAfter, DaysRemaining: rec.DaysRemaining,
		Status: string(rec.Status), Source: string(rec.Source),
		Freshness: string(rec.Freshness), Verified: rec.Verified,
		EndpointKind: string(rec.EndpointKind),
		ExternallyManaged: rec.ExternallyManaged,
		CollectedAt: rec.CollectedAt,
	}
	if exposeNode {
		out.Node = safeName(rec.Node)
		out.NodeRole = enumOrEmpty(rec.NodeRole)
	}
	return out
}

func safeCSR(c domain.CSRRecord, exposeNode bool) SafeCSRRecord {
	out := SafeCSRRecord{
		Name: safeName(c.Name), SignerName: safeName(c.SignerName),
		State: enumOrEmpty(c.State), CreatedAt: c.CreatedAt,
	}
	if exposeNode {
		out.NodeName = safeName(c.NodeName)
	}
	return out
}

func safeNodeSummary(n domain.NodeCertSummary, exposeNode bool) SafeNodeCertSummary {
	out := SafeNodeCertSummary{
		Role: enumOrEmpty(n.Role),
		AccessState: string(n.AccessState),
		Coverage: string(n.Coverage),
		ControlPlane: string(n.ControlPlane),
		Rotation: SafeNodeRotation{State: string(n.Rotation.State), Source: string(n.Rotation.Source)},
	}
	if exposeNode {
		out.NodeName = safeName(n.NodeName)
		out.DisplayName = safeName(n.DisplayName)
	}
	if n.RotationConfig != nil {
		out.RotationConfig = &SafeRotationCfg{
			RotateCertificates: n.RotationConfig.RotateCertificates,
			ServerTLSBootstrap:   n.RotationConfig.ServerTLSBootstrap,
		}
	}
	return out
}

func safeCheck(c domain.CertCheck) *SafeCertCheck {
	id, title, dim := strings.TrimSpace(c.ID), strings.TrimSpace(c.Title), strings.TrimSpace(c.Dimension)
	if id == "" || title == "" || !enumValue.MatchString(id) {
		return nil
	}
	if !enumValue.MatchString(dim) && dim != "" {
		dim = ""
	}
	state := string(c.State)
	if state == "" {
		state = string(domain.CheckUnknown)
	}
	return &SafeCertCheck{
		ID: id, Title: title, Dimension: dim, State: state, ObservedAt: c.ObservedAt,
	}
}

func safeName(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if nameValue.MatchString(v) {
		return v
	}
	return RedactedValue
}

func enumOrEmpty(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if enumValue.MatchString(v) {
		return v
	}
	return ""
}

func filterCertReportByNode(r domain.CertHealthReport, node string) domain.CertHealthReport {
	out := r
	out.Records = nil
	for _, rec := range r.Records {
		if rec.Node == node {
			out.Records = append(out.Records, rec)
		}
	}
	out.CSRs = nil
	for _, csr := range r.CSRs {
		if csr.NodeName == node {
			out.CSRs = append(out.CSRs, csr)
		}
	}
	out.Nodes = nil
	for _, n := range r.Nodes {
		if n.NodeName == node {
			out.Nodes = append(out.Nodes, n)
		}
	}
	out.Bindings = nil
	return out
}