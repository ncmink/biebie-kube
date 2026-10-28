package certhealth

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"biebie-kube/internal/domain"
)

// EvaluateExpiry maps NotAfter to status using configured thresholds.
func EvaluateExpiry(notAfter *time.Time, now time.Time, t domain.CertThresholds) (domain.CertStatus, *int) {
	if notAfter == nil {
		return domain.CertStatusUnknown, nil
	}
	days := daysBetween(now, notAfter.UTC())
	if notAfter.Before(now) {
		if days >= 0 {
			days = -1
		}
		return domain.CertStatusExpired, &days
	}
	if days <= t.CriticalDays {
		return domain.CertStatusCritical, &days
	}
	if days <= t.WarningDays {
		return domain.CertStatusWarning, &days
	}
	return domain.CertStatusHealthy, &days
}

func daysBetween(from, to time.Time) int {
	d := to.Sub(from)
	return int(d / (24 * time.Hour))
}

// ApplyStatus fills DaysRemaining and Status on a record.
func ApplyStatus(rec *domain.CertRecord, now time.Time, thresholds domain.CertThresholds) {
	status, days := EvaluateExpiry(rec.NotAfter, now, thresholds)
	rec.Status = status
	rec.DaysRemaining = days
}

var statusRank = map[domain.CertStatus]int{
	domain.CertStatusExpired:  5,
	domain.CertStatusCritical: 4,
	domain.CertStatusWarning:  3,
	domain.CertStatusUnknown:  2,
	domain.CertStatusHealthy:  1,
}

// RollupStatus returns the worst status across records. No records is
// unknown, never healthy.
func RollupStatus(records []domain.CertRecord) domain.CertStatus {
	if len(records) == 0 {
		return domain.CertStatusUnknown
	}
	worst := domain.CertStatusHealthy
	for _, rec := range records {
		st := rec.Status
		if st == "" {
			st = domain.CertStatusUnknown
		}
		if statusRank[st] > statusRank[worst] {
			worst = st
		}
	}
	return worst
}

// currentRecords keeps records that describe the cluster now: fresh and
// with a known status.
func currentRecords(records []domain.CertRecord) []domain.CertRecord {
	var out []domain.CertRecord
	for _, r := range records {
		if r.Freshness == domain.FreshnessFresh && r.Status != domain.CertStatusUnknown && r.Status != "" {
			out = append(out, r)
		}
	}
	return out
}

// csrcleanerTTL is how long kube-controller-manager keeps an issued CSR.
// An issued CSR older than this is not visible, so only one this recent can
// be evidence that rotation just worked.
const csrcleanerTTL = time.Hour

// RotationInput is the evidence about one node's kubelet client rotation.
type RotationInput struct {
	Provider domain.CertProvider
	Node     string
	CSRs     []domain.CSRRecord
	// CSRsListed is false when CSRs could not be read.
	CSRsListed bool
	Client     *domain.CertRecord
	Metrics    *NodeMetrics
	Config     *domain.RotationConfig
	Now        time.Time
}

const rotationUnknownReason = "No CSR or metric shows a recent renewal. An empty CSR list proves nothing: issued CSRs are deleted after about an hour."

// RotationForNode decides rotation health for one node from positive
// evidence only. Missing evidence is unknown, never ok.
func RotationForNode(in RotationInput) domain.NodeRotation {
	switch in.Provider.Distribution {
	case domain.KubeDistributionRKE2, domain.KubeDistributionK3s:
		return rancherRotation(in)
	}
	if in.Client != nil && in.Client.Freshness == domain.FreshnessFresh && in.Client.Status == domain.CertStatusExpired {
		return domain.NodeRotation{State: domain.RotationStalled, Reason: "the kubelet client certificate expired without being renewed", Source: in.Client.Source}
	}
	if in.Metrics != nil && in.Metrics.RenewErrors != nil && *in.Metrics.RenewErrors > 0 {
		return domain.NodeRotation{State: domain.RotationFailing, Reason: fmt.Sprintf("kubelet reported %.0f certificate renewal errors in the last %s", *in.Metrics.RenewErrors, renewErrorWindow), Source: domain.CertSourceMetrics}
	}
	var pendingStale, pendingFresh, denied *domain.CSRRecord
	var issued *domain.CSRRecord
	for i := range in.CSRs {
		csr := &in.CSRs[i]
		if csr.NodeName != in.Node || csr.SignerName != csrSignerKubeletClient {
			continue
		}
		switch csr.State {
		case "denied", "failed":
			denied = csr
		case "pending", "approved":
			if in.Now.Sub(csr.CreatedAt) > pendingCSRAge {
				pendingStale = csr
			} else {
				pendingFresh = csr
			}
		case "issued":
			if in.Now.Sub(csr.CreatedAt) <= csrcleanerTTL && (issued == nil || csr.CreatedAt.After(issued.CreatedAt)) {
				issued = csr
			}
		}
	}
	switch {
	case denied != nil:
		return domain.NodeRotation{State: domain.RotationFailing, Reason: fmt.Sprintf("CSR %s was %s", denied.Name, denied.State), Source: domain.CertSourceAPI}
	case pendingStale != nil:
		return domain.NodeRotation{State: domain.RotationStalled, Reason: fmt.Sprintf("CSR %s has been pending for %s", pendingStale.Name, pendingStale.Age), Source: domain.CertSourceAPI}
	case in.Config != nil && in.Config.RotateCertificates != nil && !*in.Config.RotateCertificates:
		return domain.NodeRotation{State: domain.RotationStalled, Reason: "rotateCertificates is false; kubelet will not renew its client certificate", Source: domain.CertSourceAPI}
	case pendingFresh != nil:
		return domain.NodeRotation{State: domain.RotationInProgress, Reason: fmt.Sprintf("CSR %s is waiting for approval", pendingFresh.Name), Source: domain.CertSourceAPI}
	case issued != nil:
		return domain.NodeRotation{State: domain.RotationOK, Reason: fmt.Sprintf("CSR %s was issued %s ago", issued.Name, issued.Age), Source: domain.CertSourceAPI}
	case in.Metrics != nil && in.Metrics.RenewErrors != nil && in.Metrics.TTLSeconds != nil && *in.Metrics.TTLSeconds > 0:
		return domain.NodeRotation{State: domain.RotationOK, Reason: fmt.Sprintf("no renewal errors in the last %s and the current certificate is valid", renewErrorWindow), Source: domain.CertSourceMetrics}
	}
	reason := rotationUnknownReason
	if !in.CSRsListed {
		reason = "CSRs could not be read. " + reason
	}
	return domain.NodeRotation{State: domain.RotationUnknown, Reason: reason}
}

// rancherRotation: RKE2 and k3s renew certificates when the service starts
// inside the renewal window, so the useful question is whether a restart is
// due, not whether a CSR was approved.
func rancherRotation(in RotationInput) domain.NodeRotation {
	window := in.Provider.RenewalWindowDays
	if window == 0 {
		window = renewalWindowOld
	}
	name := distributionLabel(in.Provider.Distribution)
	c := in.Client
	if c == nil || c.Freshness != domain.FreshnessFresh || c.DaysRemaining == nil {
		return domain.NodeRotation{
			State:  domain.RotationUnknown,
			Reason: fmt.Sprintf("kubelet client expiry is not known for this node; %s renews certificates on service start within %d days of expiry", name, window),
		}
	}
	days := *c.DaysRemaining
	switch {
	case c.Status == domain.CertStatusExpired:
		return domain.NodeRotation{State: domain.RotationStalled, Reason: fmt.Sprintf("the certificate expired; %s was not restarted inside the renewal window", name), Source: c.Source}
	case days <= window:
		return domain.NodeRotation{State: domain.RotationDue, Reason: fmt.Sprintf("%d days left, inside the %d-day window: certificates renew the next time %s restarts on this node", days, window, name), Source: c.Source}
	}
	return domain.NodeRotation{State: domain.RotationNotDue, Reason: fmt.Sprintf("%d days left; renewal starts at %d days on the next %s restart", days, window, name), Source: c.Source}
}

// rancherAdvisory is the lifecycle note shown when renewal is due.
func rancherAdvisory(p domain.CertProvider, rot domain.NodeRotation) string {
	if rot.State != domain.RotationDue && rot.State != domain.RotationStalled {
		return ""
	}
	svc := "rke2-server or rke2-agent"
	if p.Distribution == domain.KubeDistributionK3s {
		svc = "k3s or k3s-agent"
	}
	return fmt.Sprintf("Restart %s on this node in a maintenance window to renew its certificates (Biebie Kube does not do this).", svc)
}

// isVirtualNode reports nodes whose kubelet the provider runs, such as EKS
// Fargate or virtual-kubelet: their certificates cannot be checked.
func isVirtualNode(labels map[string]string) (bool, string) {
	if labels["eks.amazonaws.com/compute-type"] == "fargate" {
		return true, "EKS Fargate node; AWS manages its kubelet"
	}
	if labels["type"] == "virtual-kubelet" || labels["kubernetes.azure.com/managed"] == "virtual-kubelet" {
		return true, "virtual-kubelet node; it has no kubelet certificate to check"
	}
	return false, ""
}

// DisplayNames maps node names to the shortest label that is still unique,
// so a node is shown once and never as both "node1" and "node1.example.com".
func DisplayNames(names []string) map[string]string {
	short := func(n string) string { h, _, _ := strings.Cut(n, "."); return h }
	count := map[string]int{}
	full := map[string]bool{}
	for _, n := range names {
		count[strings.ToLower(short(n))]++
		full[strings.ToLower(n)] = true
	}
	out := make(map[string]string, len(names))
	for _, n := range names {
		s := short(n)
		if s != n && (count[strings.ToLower(s)] > 1 || full[strings.ToLower(s)]) {
			out[n] = n
			continue
		}
		out[n] = s
	}
	return out
}

// CoverageCounts tallies node kubelet coverage.
func CoverageCounts(nodes []domain.NodeCertSummary) domain.CertCoverageCounts {
	c := domain.CertCoverageCounts{Total: len(nodes)}
	for _, n := range nodes {
		switch n.Coverage {
		case domain.NodeCoverageChecked:
			c.Checked++
		case domain.NodeCoverageStale:
			c.Stale++
		case domain.NodeCoverageNotApplicable:
			c.NotApplicable++
		default:
			c.Unchecked++
		}
	}
	return c
}

var dimensionRank = map[domain.DimensionState]int{
	domain.DimensionExpired:       7,
	domain.DimensionCritical:      6,
	domain.DimensionWarning:       5,
	domain.DimensionIncomplete:    4,
	domain.DimensionUnknown:       3,
	domain.DimensionHealthy:       2,
	domain.DimensionNotApplicable: 1,
}

func worseDimension(a, b domain.DimensionState) domain.DimensionState {
	if dimensionRank[b] > dimensionRank[a] {
		return b
	}
	return a
}

func dimensionFromStatus(s domain.CertStatus) domain.DimensionState {
	switch s {
	case domain.CertStatusExpired:
		return domain.DimensionExpired
	case domain.CertStatusCritical:
		return domain.DimensionCritical
	case domain.CertStatusWarning:
		return domain.DimensionWarning
	case domain.CertStatusHealthy:
		return domain.DimensionHealthy
	}
	return domain.DimensionUnknown
}

// EvaluateDimensions computes the four dimensions from records, nodes and
// checks. Checks only make a dimension worse: an error downgrades healthy to
// unknown, and warning or critical checks raise it.
func EvaluateDimensions(records []domain.CertRecord, nodes []domain.NodeCertSummary, checks []domain.CertCheck) domain.CertDimensions {
	var d domain.CertDimensions

	cur := currentRecords(records)
	if len(cur) == 0 {
		d.Expiry = domain.CertDimension{State: domain.DimensionUnknown, Summary: "No certificate has current, checked expiry data."}
	} else {
		worst := RollupStatus(cur)
		bad := 0
		for _, r := range cur {
			if r.Status != domain.CertStatusHealthy {
				bad++
			}
		}
		d.Expiry = domain.CertDimension{State: dimensionFromStatus(worst), Summary: fmt.Sprintf("%d of %d checked certificates are inside a warning window or expired.", bad, len(cur))}
		if bad == 0 {
			d.Expiry.Summary = fmt.Sprintf("All %d checked certificates are outside the warning window. Unchecked certificates are not included.", len(cur))
		}
	}

	d.Rotation = rotationDimension(nodes)
	d.Coverage = coverageDimension(nodes)
	d.Freshness = freshnessDimension(records)

	for _, c := range checks {
		dim := map[string]*domain.CertDimension{"expiry": &d.Expiry, "rotation": &d.Rotation, "coverage": &d.Coverage, "freshness": &d.Freshness}[c.Dimension]
		if dim == nil {
			continue
		}
		switch c.State {
		case domain.CheckError:
			if dim.State == domain.DimensionHealthy || dim.State == domain.DimensionNotApplicable {
				dim.State = domain.DimensionUnknown
				dim.Summary = strings.TrimSpace(dim.Summary + " " + c.Title + " failed.")
			}
		case domain.CheckWarning:
			dim.State = worseDimension(dim.State, domain.DimensionWarning)
		case domain.CheckCritical:
			dim.State = worseDimension(dim.State, domain.DimensionCritical)
		}
	}
	return d
}

func rotationDimension(nodes []domain.NodeCertSummary) domain.CertDimension {
	counts := map[domain.RotationState]int{}
	applicable := 0
	for _, n := range nodes {
		if n.Coverage == domain.NodeCoverageNotApplicable {
			continue
		}
		counts[n.Rotation.State]++
		if n.Rotation.State != domain.RotationNotApplicable {
			applicable++
		}
	}
	if applicable == 0 {
		if len(nodes) == 0 {
			return domain.CertDimension{State: domain.DimensionUnknown, Summary: "No nodes were listed."}
		}
		return domain.CertDimension{State: domain.DimensionNotApplicable, Summary: "Rotation is not tracked for these nodes."}
	}
	switch {
	case counts[domain.RotationFailing]+counts[domain.RotationStalled] > 0:
		return domain.CertDimension{State: domain.DimensionCritical, Summary: fmt.Sprintf("Rotation is failing or stalled on %d node(s).", counts[domain.RotationFailing]+counts[domain.RotationStalled])}
	case counts[domain.RotationDue] > 0:
		return domain.CertDimension{State: domain.DimensionWarning, Summary: fmt.Sprintf("%d node(s) are inside the renewal window and renew on the next service restart.", counts[domain.RotationDue])}
	case counts[domain.RotationUnknown] > 0:
		return domain.CertDimension{State: domain.DimensionUnknown, Summary: fmt.Sprintf("Rotation is confirmed on %d of %d node(s); the rest have no positive evidence.", applicable-counts[domain.RotationUnknown], applicable)}
	}
	return domain.CertDimension{State: domain.DimensionHealthy, Summary: fmt.Sprintf("Rotation is confirmed or not yet due on all %d node(s).", applicable)}
}

func coverageDimension(nodes []domain.NodeCertSummary) domain.CertDimension {
	c := CoverageCounts(nodes)
	applicable := c.Total - c.NotApplicable
	if c.Total == 0 {
		return domain.CertDimension{State: domain.DimensionUnknown, Summary: "No nodes were listed."}
	}
	if applicable == 0 {
		return domain.CertDimension{State: domain.DimensionNotApplicable, Summary: "No node has a kubelet certificate that can be checked."}
	}
	cpMissing := 0
	for _, n := range nodes {
		if n.ControlPlane == domain.NodeCoverageUnchecked || n.ControlPlane == domain.NodeCoverageStale {
			cpMissing++
		}
	}
	summary := fmt.Sprintf("%d/%d nodes checked", c.Checked, applicable)
	if c.Stale > 0 {
		summary += fmt.Sprintf(", %d stale", c.Stale)
	}
	if cpMissing > 0 {
		summary += fmt.Sprintf("; control plane certificates unchecked on %d node(s)", cpMissing)
	}
	summary += "."
	if c.Checked < applicable || cpMissing > 0 {
		return domain.CertDimension{State: domain.DimensionIncomplete, Summary: summary}
	}
	return domain.CertDimension{State: domain.DimensionHealthy, Summary: summary}
}

func freshnessDimension(records []domain.CertRecord) domain.CertDimension {
	stale, fresh := 0, 0
	for _, r := range records {
		switch r.Freshness {
		case domain.FreshnessStale:
			stale++
		case domain.FreshnessFresh:
			fresh++
		}
	}
	switch {
	case stale > 0:
		return domain.CertDimension{State: domain.DimensionIncomplete, Summary: fmt.Sprintf("%d record(s) are stale and do not count; re-run the checks to refresh them.", stale)}
	case fresh == 0:
		return domain.CertDimension{State: domain.DimensionUnknown, Summary: "No current certificate data."}
	}
	return domain.CertDimension{State: domain.DimensionHealthy, Summary: fmt.Sprintf("All %d record(s) are current.", fresh)}
}

// Overall combines the dimensions: a real problem first, then missing or
// stale coverage, then unknowns. Healthy needs every dimension healthy or
// not applicable.
func Overall(d domain.CertDimensions) domain.DimensionState {
	all := []domain.DimensionState{d.Expiry.State, d.Rotation.State, d.Coverage.State, d.Freshness.State}
	for _, want := range []domain.DimensionState{domain.DimensionExpired, domain.DimensionCritical, domain.DimensionWarning, domain.DimensionIncomplete, domain.DimensionUnknown} {
		for _, s := range all {
			if s == want {
				return want
			}
		}
	}
	for _, s := range all {
		if s == domain.DimensionHealthy {
			return domain.DimensionHealthy
		}
	}
	return domain.DimensionUnknown
}

func sortNodes(nodes []domain.NodeCertSummary) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].Role != nodes[j].Role {
			return nodes[i].Role == "control-plane"
		}
		return nodes[i].NodeName < nodes[j].NodeName
	})
}
