package incident

import (
	"time"

	"biebie-kube/internal/domain"
)

// EvidenceBundle is the bounded snapshot rules evaluate.
type EvidenceBundle struct {
	RootRef domain.ResourceRef
	RootUID string

	Pod       *domain.PodDetail
	Node      *domain.NodeDetail
	NodePods  *domain.NodePods
	Events    []domain.EventRow
	EventsOK  bool
	EventsErr string
	// PodEvents are warning events from a sample of pods stuck on a node.
	// They are not the node's own events, which stay in Events.
	PodEvents []domain.EventRow
	// NodeCapacity is cluster node GPU/CPU headroom for pod scheduling hints.
	NodeCapacity []domain.NodeCapacity
	Related      []domain.RelatedGroup
	Inspect      *domain.ResourceInspect
	Properties   map[string]string

	// Certificate health enrichment (optional).
	CertCSRs   []domain.CSRRecord
	CertClient *domain.CertRecord

	Evidence []domain.IncidentEvidence
	Scopes   []string
	Missing  []string
	Withheld []string
	Issues   []domain.IncidentIssue

	sources []domain.IncidentSource
}

func (b *EvidenceBundle) addEvidence(item domain.IncidentEvidence) {
	b.Evidence = append(b.Evidence, item)
}

func (b *EvidenceBundle) noteScope(scope string) {
	b.Scopes = appendUnique(b.Scopes, scope)
	now := time.Now().UTC()
	b.noteSource(scope, domain.SourceAvailable, &now)
}

func (b *EvidenceBundle) noteMissing(scope string) {
	b.Missing = appendUnique(b.Missing, scope)
	b.noteSource(scope, domain.SourceUnavailable, nil)
}

// noteWithheld records a source the grant does not authorize. It was not
// queried; its absence says nothing about the cluster.
func (b *EvidenceBundle) noteWithheld(scope string) {
	b.Withheld = appendUnique(b.Withheld, scope)
	b.noteSource(scope, domain.SourceWithheldByGrant, nil)
}

func (b *EvidenceBundle) noteUnsupported(scope string) {
	b.Missing = appendUnique(b.Missing, scope)
	b.noteSource(scope, domain.SourceUnsupported, nil)
}

// noteSource keeps the most restrictive availability seen for a source, so a
// later success never masks an earlier withholding or failure.
func (b *EvidenceBundle) noteSource(scope string, availability domain.SourceAvailability, at *time.Time) {
	for i := range b.sources {
		if b.sources[i].Source != scope {
			continue
		}
		if availabilityRank(availability) > availabilityRank(b.sources[i].Availability) {
			b.sources[i].Availability = availability
			b.sources[i].ObservedAt = at
		}
		return
	}
	b.sources = append(b.sources, domain.IncidentSource{Source: scope, Availability: availability, ObservedAt: at})
}

func availabilityRank(a domain.SourceAvailability) int {
	switch a {
	case domain.SourceWithheldByGrant:
		return 5
	case domain.SourceUnsupported:
		return 4
	case domain.SourceUnavailable, domain.SourceMetricsUnavailable:
		return 3
	case domain.SourcePartial, domain.SourceNotCollected:
		return 2
	default:
		return 1
	}
}

// notePartial records a source that answered within a bound it hit.
func (b *EvidenceBundle) notePartial(scope string) {
	b.Scopes = appendUnique(b.Scopes, scope)
	now := time.Now().UTC()
	b.noteSource(scope, domain.SourcePartial, &now)
}

// noteNotApplicable records a source that cannot describe this subject. It
// does not reduce coverage.
func (b *EvidenceBundle) noteNotApplicable(scope string) {
	b.noteSource(scope, domain.SourceNotApplicable, nil)
}

// noteNotCollected records an authorized source that was never read.
func (b *EvidenceBundle) noteNotCollected(scope string) {
	b.noteSource(scope, domain.SourceNotCollected, nil)
}

// noteMetricsUnavailable records an authorized metrics read that the cluster
// does not serve (metrics-server absent or RBAC denied).
func (b *EvidenceBundle) noteMetricsUnavailable(scope string) {
	b.Missing = appendUnique(b.Missing, scope)
	b.noteSource(scope, domain.SourceMetricsUnavailable, nil)
}

func appendUnique(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

func coverageFrom(bundle EvidenceBundle) domain.IncidentCoverage {
	state := domain.CoverageComplete
	if len(bundle.Missing) > 0 || len(bundle.Withheld) > 0 {
		state = domain.CoveragePartial
	}
	for _, src := range bundle.sources {
		if src.Availability == domain.SourcePartial || src.Availability == domain.SourceNotCollected {
			state = domain.CoveragePartial
		}
	}
	if bundle.Pod == nil && bundle.Inspect == nil && bundle.Node == nil {
		state = domain.CoverageUnknown
	}
	return domain.IncidentCoverage{
		State:      state,
		ObservedAt: time.Now().UTC(),
		Scopes:     bundle.Scopes,
		Missing:    bundle.Missing,
		Withheld:   bundle.Withheld,
		Sources:    append([]domain.IncidentSource(nil), bundle.sources...),
	}
}
