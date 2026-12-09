package export

import (
	"regexp"
	"strings"
	"time"

	"biebie-kube/internal/argocd"
	"biebie-kube/internal/domain"
)

const maxDriftDifferences = 50

// GitOpsStatusOptions controls namespace and identity disclosure.
type GitOpsStatusOptions struct {
	NamespaceFilter string
	AllowAppNS      func(string) bool
	ExposeSources   bool
}

// GitOpsStatusResult is the get_gitops_status payload.
type GitOpsStatusResult struct {
	SchemaVersion string                `json:"schemaVersion"`
	ClusterID     string                `json:"clusterId"`
	SessionEpoch  string                `json:"sessionEpoch,omitempty"`
	Mode          string                `json:"mode"`
	Installed     bool                  `json:"installed"`
	Applications  []SafeArgoApplication `json:"applications,omitempty"`
	Ownership     *SafeOwnership        `json:"ownership,omitempty"`
	Coverage      CoverageEnvelope      `json:"coverage"`
	ObservedAt    time.Time             `json:"observedAt"`
}

type SafeArgoApplication struct {
	Namespace            string `json:"namespace"`
	Name                 string `json:"name"`
	Sync                 string `json:"sync,omitempty"`
	HealthStatus         string `json:"healthStatus,omitempty"`
	Health               string `json:"health,omitempty"`
	Project              string `json:"project,omitempty"`
	DestinationNamespace string `json:"destinationNamespace,omitempty"`
	DestinationCluster   string `json:"destinationCluster,omitempty"`
}

type SafeOwnership struct {
	Subject      SubjectRef      `json:"subject"`
	Status       string          `json:"status"`
	Confidence   string          `json:"confidence"`
	Uncertainty  string          `json:"uncertainty,omitempty"`
	Application  *SafeAppRef     `json:"application,omitempty"`
	AppWithheld  bool            `json:"applicationWithheld,omitempty"`
	Sources      []SafeGitSource `json:"sources,omitempty"`
	CoverageNote string          `json:"coverageNote,omitempty"`
}

type SafeAppRef struct {
	Namespace    string `json:"namespace"`
	Name         string `json:"name"`
	Sync         string `json:"sync,omitempty"`
	HealthStatus string `json:"healthStatus,omitempty"`
	Health       string `json:"health,omitempty"`
	Project      string `json:"project,omitempty"`
}

type SafeGitSource struct {
	Host       string `json:"host,omitempty"`
	Repository string `json:"repository,omitempty"`
	Revision   string `json:"revision,omitempty"`
	Path       string `json:"path,omitempty"`
	Chart      string `json:"chart,omitempty"`
	Renderer   string `json:"renderer,omitempty"`
	Certainty  string `json:"certainty,omitempty"`
}

// GitOpsDriftResult is the get_gitops_drift payload.
//
// RequestState says the call finished. ComparisonAvailability says whether a
// desired-versus-live comparison was actually made; Coverage describes that
// comparison and is "unavailable" when none was made. SourceFreshness says
// whether the compared commit is provably the Application's revision.
type GitOpsDriftResult struct {
	SchemaVersion          string             `json:"schemaVersion"`
	ClusterID              string             `json:"clusterId"`
	SessionEpoch           string             `json:"sessionEpoch,omitempty"`
	Subject                SubjectRef         `json:"subject"`
	RequestState           string             `json:"requestState"`
	ComparisonAvailability string             `json:"comparisonAvailability"`
	SourceFreshness        string             `json:"sourceFreshness"`
	Search                 SafeManifestSearch `json:"search"`
	Comparison             SafeComparison     `json:"comparison"`
	Coverage               CoverageEnvelope   `json:"coverage"`
	ObservedAt             time.Time          `json:"observedAt"`
	Truncated              bool               `json:"truncated,omitempty"`
}

// Source freshness values for GitOpsDriftResult.
const (
	FreshnessPinnedCommit        = "pinned_commit"
	FreshnessCachedRefUnverified = "cached_ref_unverified"
	FreshnessNotObserved         = "not_observed"
)

type SafeManifestSearch struct {
	Certainty  string `json:"certainty"`
	ReasonCode string `json:"reasonCode,omitempty"`
	Commit     string `json:"commit,omitempty"`
	Repository string `json:"repository,omitempty"`
	Path       string `json:"path,omitempty"`
	Scanned    int    `json:"scanned,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

type SafeComparison struct {
	State          string          `json:"state"`
	Blocker        string          `json:"blocker,omitempty"`
	Meaningful     int             `json:"meaningful"`
	SystemManaged  int             `json:"systemManaged"`
	Explained      int             `json:"explained"`
	NeedsAttention int             `json:"needsAttention"`
	Redacted       bool            `json:"redacted,omitempty"`
	Differences    []SafeDriftDiff `json:"differences,omitempty"`
}

type SafeDriftDiff struct {
	Path           string                `json:"path"`
	Kind           string                `json:"kind"`
	Class          string                `json:"class"`
	Label          string                `json:"label,omitempty"`
	Subject        string                `json:"subject,omitempty"`
	Source         string                `json:"source,omitempty"`
	Live           string                `json:"live,omitempty"`
	SourceImplicit bool                  `json:"sourceImplicit,omitempty"`
	Redacted       bool                  `json:"redacted,omitempty"`
	Explanation    *SafeDriftExplanation `json:"explanation,omitempty"`
}

type SafeDriftExplanation struct {
	Cause             string `json:"cause"`
	Confidence        string `json:"confidence"`
	Attention         string `json:"attention"`
	ApplicationIgnore string `json:"applicationIgnore,omitempty"`
	ManagedBy         string `json:"managedBy,omitempty"`
}

var (
	gitopsPathSafe = regexp.MustCompile(`^[a-z0-9]([a-z0-9._\[\]=-]{0,253}[a-z0-9])?$`)
	shaPattern     = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

// GitOpsStatusFromApplications builds application summary mode output.
func GitOpsStatusFromApplications(clusterID string, rows []argocd.ApplicationSummary, opts GitOpsStatusOptions, installed bool) GitOpsStatusResult {
	out := GitOpsStatusResult{
		SchemaVersion: domain.McpSchemaVersion,
		ClusterID:     clusterID,
		Mode:          "applications",
		Installed:     installed,
		ObservedAt:    time.Now().UTC(),
		Coverage:      CoverageEnvelope{State: "complete"},
	}
	filter := strings.TrimSpace(opts.NamespaceFilter)
	for _, row := range rows {
		if !opts.AllowAppNS(row.App.Namespace) {
			continue
		}
		if filter != "" && row.App.Namespace != filter {
			continue
		}
		out.Applications = append(out.Applications, safeApplicationRow(row))
	}
	if len(out.Applications) == 0 && len(rows) > 0 {
		out.Coverage.State = "partial"
		out.Coverage.Withheld = append(out.Coverage.Withheld, CoverageWithheld{
			Scope: "applications", Code: contractWithheld,
		})
	}
	return out
}

const contractWithheld = "withheld_by_grant"

func safeApplicationRow(row argocd.ApplicationSummary) SafeArgoApplication {
	destCluster := "in_cluster"
	if !row.InClusterDestination {
		destCluster = "withheld"
	}
	app := SafeArgoApplication{
		Namespace:            safeName(row.App.Namespace),
		Name:                 safeName(row.App.Name),
		Sync:                 enumOrGitops(row.App.Sync),
		HealthStatus:         enumOrGitops(row.App.HealthStatus),
		Health:               string(row.App.Health),
		Project:              safeName(row.App.Project),
		DestinationNamespace: safeName(row.DestinationNamespace),
		DestinationCluster:   destCluster,
	}
	return app
}

// GitOpsStatusFromOwnership builds resource ownership mode output.
func GitOpsStatusFromOwnership(clusterID string, own domain.ResourceOwnership, opts GitOpsStatusOptions) GitOpsStatusResult {
	subject := SubjectRef{Kind: string(own.Ref.Kind), Namespace: own.Ref.Namespace, Name: own.Ref.Name}
	out := GitOpsStatusResult{
		SchemaVersion: domain.McpSchemaVersion,
		ClusterID:     clusterID,
		Mode:          "ownership",
		Installed:     own.Installed,
		ObservedAt:    time.Now().UTC(),
		Coverage:      ownershipCoverage(own),
		Ownership: &SafeOwnership{
			Subject:     subject,
			Status:      string(own.Status),
			Confidence:  string(own.Confidence),
			Uncertainty: string(own.Uncertainty),
		},
	}
	if own.App != nil && opts.AllowAppNS(own.App.Namespace) {
		out.Ownership.Application = &SafeAppRef{
			Namespace: safeName(own.App.Namespace), Name: safeName(own.App.Name),
			Sync: enumOrGitops(own.App.Sync), HealthStatus: enumOrGitops(own.App.HealthStatus),
			Health: string(own.App.Health), Project: safeName(own.App.Project),
		}
		if opts.ExposeSources {
			for _, src := range own.Sources {
				out.Ownership.Sources = append(out.Ownership.Sources, safeGitSource(src))
			}
		}
	} else if own.App != nil {
		out.Ownership.AppWithheld = true
		out.Ownership.CoverageNote = "application_identity_withheld"
	}
	return out
}

func ownershipCoverage(own domain.ResourceOwnership) CoverageEnvelope {
	state := "complete"
	if own.Status == domain.OwnershipStatusUnknown || own.Uncertainty != domain.UncertaintyNone {
		state = "partial"
	}
	return CoverageEnvelope{State: state}
}

func safeGitSource(src domain.GitSource) SafeGitSource {
	return SafeGitSource{
		Host: safeName(src.Host), Repository: safeRepo(src.Repository),
		Revision: safeRevision(src.Revision), Path: safePath(src.Path),
		Chart: safeName(src.Chart), Renderer: string(src.Renderer),
		Certainty: string(src.Certainty),
	}
}

func safeRepo(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if len(v) > 200 || strings.Contains(v, "@") || strings.Contains(v, ":") && strings.Contains(v, "//") {
		return RedactedValue
	}
	return v
}

func safeRevision(v string) string {
	v = strings.TrimSpace(v)
	if shaPattern.MatchString(v) {
		return v
	}
	if nameValue.MatchString(v) || enumValue.MatchString(v) {
		return v
	}
	return ""
}

func safePath(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.Contains(v, "..") {
		return ""
	}
	if len(v) > 250 {
		return RedactedValue
	}
	return v
}

// GitOpsDriftFromSource projects Compare output for MCP.
func GitOpsDriftFromSource(clusterID string, state domain.SourceState, exposeHPA bool) GitOpsDriftResult {
	subject := SubjectRef{Kind: string(state.Ref.Kind), Namespace: state.Ref.Namespace, Name: state.Ref.Name}
	out := GitOpsDriftResult{
		SchemaVersion: domain.McpSchemaVersion,
		ClusterID:     clusterID,
		Subject:       subject,
		RequestState:  "completed",
		ObservedAt:    time.Now().UTC(),
		Search:        safeManifestSearch(state.Search),
		Comparison:    safeComparison(state.Comparison, exposeHPA),
	}
	switch {
	case state.Search.Commit == "":
		out.SourceFreshness = FreshnessNotObserved
	case state.Search.RevisionPinned:
		out.SourceFreshness = FreshnessPinnedCommit
	default:
		out.SourceFreshness = FreshnessCachedRefUnverified
	}

	if state.Comparison.State == domain.ComparisonUnavailable || state.Comparison.State == "" {
		out.ComparisonAvailability = "unavailable"
		out.Coverage = CoverageEnvelope{State: "unavailable"}
		return out
	}
	out.ComparisonAvailability = "available"
	out.Coverage = CoverageEnvelope{State: "complete"}
	if state.Search.Truncated {
		out.Coverage.State = "partial"
	}
	if out.SourceFreshness != FreshnessPinnedCommit {
		out.Coverage.State = "partial"
		out.Coverage.Withheld = append(out.Coverage.Withheld, CoverageWithheld{
			Scope: "desired_revision", Code: "unverified",
		})
	}
	return out
}

func safeManifestSearch(search domain.ManifestSearch) SafeManifestSearch {
	out := SafeManifestSearch{
		Certainty:  string(search.Certainty),
		Scanned:    search.Scanned,
		Truncated:  search.Truncated,
		ReasonCode: reasonCode(search.Reason),
	}
	if search.Commit != "" && shaPattern.MatchString(search.Commit) {
		out.Commit = search.Commit
	}
	if search.Located != nil {
		out.Path = safePath(search.Located.Path)
		out.Repository = safeRepo(search.Located.Repository)
	}
	return out
}

func reasonCode(reason string) string {
	r := strings.ToLower(reason)
	switch {
	case strings.Contains(r, "mirror"):
		return "cache_miss"
	case strings.Contains(r, "no branch, tag or commit"):
		return "revision_not_cached"
	case strings.Contains(r, "helm") || strings.Contains(r, "kustomize") || strings.Contains(r, "plugin"):
		return "generated"
	case strings.Contains(r, "more than one"):
		return "ambiguous"
	default:
		return ""
	}
}

func safeComparison(comp domain.StateComparison, exposeHPA bool) SafeComparison {
	out := SafeComparison{
		State: string(comp.State), Blocker: string(comp.Blocker),
		Meaningful: comp.Meaningful, SystemManaged: comp.SystemManaged,
		Explained: comp.Explained, NeedsAttention: comp.NeedsAttention,
		Redacted: comp.Redacted,
	}
	for i, d := range comp.Differences {
		if i >= maxDriftDifferences {
			break
		}
		if d.Class != domain.DifferenceMeaningful {
			continue
		}
		out.Differences = append(out.Differences, projectDriftDiff(d, exposeHPA))
	}
	return out
}

func projectDriftDiff(d domain.StateDifference, exposeHPA bool) SafeDriftDiff {
	out := SafeDriftDiff{
		Path: safeDiffPath(d.Path), Kind: string(d.Kind), Class: string(d.Class),
		Label: safeShortText(d.Label), Subject: safeShortText(d.Subject),
		SourceImplicit: d.SourceImplicit,
	}
	allowSrc, allowLive := driftScalarsAllowed(d.Path)
	if d.Redacted || !allowSrc {
		out.Redacted = true
	} else {
		out.Source = safeScalarValue(d.Source, d.Path)
	}
	if d.Redacted || !allowLive {
		out.Redacted = true
	} else {
		out.Live = safeScalarValue(d.Live, d.Path)
	}
	if d.Explanation != nil {
		out.Explanation = projectDriftExplanation(d.Explanation, exposeHPA)
	}
	return out
}

func projectDriftExplanation(ex *domain.DifferenceExplanation, exposeHPA bool) *SafeDriftExplanation {
	if ex == nil {
		return nil
	}
	out := &SafeDriftExplanation{
		Cause: string(ex.Cause), Confidence: string(ex.Confidence),
		Attention: string(ex.Attention), ApplicationIgnore: ex.ApplicationIgnore,
	}
	if exposeHPA && ex.ManagedBy != "" && !strings.Contains(strings.ToLower(ex.ManagedBy), "autoscaler") {
		out.ManagedBy = safeShortText(ex.ManagedBy)
	} else if ex.ManagedBy != "" {
		out.ManagedBy = "controller_withheld"
	}
	return out
}

func driftScalarsAllowed(path string) (source, live bool) {
	path = strings.ToLower(path)
	switch {
	case path == "spec.replicas":
		return true, true
	case strings.HasSuffix(path, ".resources.requests.cpu"), strings.HasSuffix(path, ".resources.requests.memory"),
		strings.HasSuffix(path, ".resources.limits.cpu"), strings.HasSuffix(path, ".resources.limits.memory"):
		return true, true
	case strings.HasPrefix(path, "spec.strategy."):
		return true, true
	case path == "spec.suspend", path == "spec.minavailable", path == "spec.maxunavailable":
		return true, true
	case strings.HasSuffix(path, ".image"):
		return driftImageAllowed(path)
	default:
		return false, false
	}
}

func driftImageAllowed(path string) (bool, bool) {
	if !strings.Contains(path, "containers[") {
		return false, false
	}
	return true, true
}

func safeScalarValue(v, path string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(path), ".image") {
		return scrubImageRef(v)
	}
	if resourceValue.MatchString(v) || intValue.MatchString(v) || boolValue.MatchString(v) || enumValue.MatchString(v) {
		return v
	}
	return RedactedValue
}

func scrubImageRef(v string) string {
	if at := strings.LastIndex(v, "@"); at > 0 {
		v = v[:at]
	}
	if i := strings.Index(v, "://"); i >= 0 {
		v = v[i+3:]
	}
	if slash := strings.Index(v, "/"); slash >= 0 {
		v = v[slash+1:]
	}
	if len(v) > 254 {
		return RedactedValue
	}
	return v
}

func safeDiffPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || !gitopsPathSafe.MatchString(p) {
		return RedactedValue
	}
	return p
}

func enumOrGitops(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if enumValue.MatchString(v) {
		return v
	}
	return ""
}

func safeShortText(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if len(v) > 64 {
		return ""
	}
	if strings.ContainsAny(v, "\n\r@/\\") {
		return ""
	}
	return v
}
