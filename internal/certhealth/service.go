package certhealth

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"biebie-kube/internal/cluster"
	"biebie-kube/internal/domain"
)

const defaultImportFreshnessDays = 7

// SettingsStore persists per-cluster settings. Nil keeps them in memory.
type SettingsStore interface {
	CertHealthSettings(clusterID string) domain.CertHealthSettings
	SetCertHealthSettings(clusterID string, settings domain.CertHealthSettings) error
}

// Service collects certificate health and holds session-scoped imports.
// It only reads from the cluster: no create, update, approve or proxy-to-node
// call is made, and nothing on a node is changed.
type Service struct {
	clusters *cluster.Manager
	store    SettingsStore

	mu       sync.Mutex
	imports  map[string]map[string]*nodeImportState // clusterID -> nodeName -> state
	settings map[string]domain.CertHealthSettings
}

type nodeImportState struct {
	Records  []domain.CertRecord
	Rotation domain.RotationConfig
}

// NewService wires certificate health.
func NewService(clusters *cluster.Manager, store SettingsStore) *Service {
	return &Service{
		clusters: clusters,
		store:    store,
		imports:  make(map[string]map[string]*nodeImportState),
		settings: make(map[string]domain.CertHealthSettings),
	}
}

// Settings returns the per-cluster settings.
func (s *Service) Settings(clusterID string) domain.CertHealthSettings {
	if s.store != nil {
		return s.store.CertHealthSettings(clusterID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings[clusterID]
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// SetSettings validates and stores the per-cluster settings.
func (s *Service) SetSettings(clusterID string, settings domain.CertHealthSettings) error {
	if settings.ProviderOverride == domain.KubeDistributionUnknown {
		settings.ProviderOverride = ""
	}
	if settings.ProviderOverride != "" && !KnownDistribution(settings.ProviderOverride) {
		return fmt.Errorf("unknown provider %q", settings.ProviderOverride)
	}
	if p := settings.Prometheus; p != nil {
		p.Namespace = strings.TrimSpace(p.Namespace)
		p.Service = strings.TrimSpace(p.Service)
		p.Port = strings.TrimSpace(p.Port)
		p.Scheme = strings.TrimSpace(p.Scheme)
		if p.Namespace == "" && p.Service == "" {
			settings.Prometheus = nil
		} else {
			if !dnsLabel.MatchString(p.Namespace) || !dnsLabel.MatchString(p.Service) {
				return fmt.Errorf("Prometheus namespace and service must be Kubernetes names")
			}
			if p.Port != "" && !dnsLabel.MatchString(p.Port) {
				return fmt.Errorf("Prometheus port must be a port number or name")
			}
			if p.Scheme != "" && p.Scheme != "http" && p.Scheme != "https" {
				return fmt.Errorf("Prometheus scheme must be http or https")
			}
		}
	}
	if s.store != nil {
		return s.store.SetCertHealthSettings(clusterID, settings)
	}
	s.mu.Lock()
	s.settings[clusterID] = settings
	s.mu.Unlock()
	return nil
}

// Report builds a fresh certificate health report.
func (s *Service) Report(ctx context.Context, clusterID string) (domain.CertHealthReport, error) {
	return s.collect(ctx, clusterID)
}

// ImportNodeData parses pasted inspection output for one node. Output that
// does not name its host is refused until a node is chosen, so it is never
// filed under a guessed or cluster-wide key.
func (s *Service) ImportNodeData(ctx context.Context, clusterID string, req domain.CertImportRequest) (domain.CertImportResult, error) {
	now := time.Now().UTC()
	thresholds := domain.DefaultCertThresholds()
	var known []string
	if client, err := s.clusters.Client(clusterID); err == nil {
		if nodes, issue := collectNodes(ctx, client.Clientset); issue == nil {
			for _, n := range nodes {
				known = append(known, n.Name)
			}
		}
	}
	out := ParseImport(clusterID, req, known, now, thresholds)
	result := domain.CertImportResult{Kind: out.Kind, NodeName: out.Node, NodeRequired: out.NodeRequired, Issues: out.Issues}
	if len(out.Issues) > 0 {
		result.AccessState = domain.NodeAccessNotConfigured
		if out.NodeRequired {
			return result, nil
		}
		return result, fmt.Errorf("%s", out.Issues[0].Message)
	}

	s.mu.Lock()
	if s.imports[clusterID] == nil {
		s.imports[clusterID] = make(map[string]*nodeImportState)
	}
	state := s.imports[clusterID][out.Node]
	if state == nil {
		state = &nodeImportState{}
		s.imports[clusterID][out.Node] = state
	}
	state.Records = upsertRecords(state.Records, out.Records)
	if out.Rotation.Source != "" {
		state.Rotation = out.Rotation
	}
	s.mu.Unlock()
	result.RecordsAdded = len(out.Records)
	result.AccessState = domain.NodeAccessImported
	return result, nil
}

// upsertRecords replaces what a new paste covers: every record of the same
// type, except generic openssl leaves, which are kept per file name.
func upsertRecords(existing, incoming []domain.CertRecord) []domain.CertRecord {
	if len(incoming) == 0 {
		return existing
	}
	type key struct {
		t    domain.CertType
		name string
	}
	drop := make(map[key]bool)
	for _, r := range incoming {
		k := key{t: r.Type}
		if r.Type == domain.CertTypeOpenSSLLeaf {
			k.name = r.Name
		}
		drop[k] = true
	}
	var kept []domain.CertRecord
	for _, r := range existing {
		k := key{t: r.Type}
		if r.Type == domain.CertTypeOpenSSLLeaf {
			k.name = r.Name
		}
		if !drop[k] {
			kept = append(kept, r)
		}
	}
	return append(kept, incoming...)
}

// ClearNodeImport removes imported data for one node (or all imports for the
// cluster when nodeName is empty).
func (s *Service) ClearNodeImport(clusterID, nodeName string) {
	s.mu.Lock()
	if m := s.imports[clusterID]; m != nil {
		if strings.TrimSpace(nodeName) == "" {
			delete(s.imports, clusterID)
		} else {
			delete(m, nodeName)
		}
	}
	s.mu.Unlock()
}

// importsFor returns a copy of a cluster's imports with freshness applied.
func (s *Service) importsFor(clusterID string, now time.Time) map[string]nodeImportState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]nodeImportState{}
	for node, st := range s.imports[clusterID] {
		cp := nodeImportState{Rotation: st.Rotation}
		for _, r := range st.Records {
			if importStale(r.CollectedAt, now) {
				markStale(&r, fmt.Sprintf("pasted %s, more than %d days ago", r.CollectedAt.Format("2006-01-02"), defaultImportFreshnessDays))
			}
			cp.Records = append(cp.Records, r)
		}
		out[node] = cp
	}
	return out
}

func importStale(at, now time.Time) bool {
	return now.Sub(at) > defaultImportFreshnessDays*24*time.Hour
}

func (s *Service) collect(ctx context.Context, clusterID string) (domain.CertHealthReport, error) {
	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return domain.CertHealthReport{}, err
	}
	report := s.collectFrom(ctx, clusterID, client.Clientset, client.RESTConfig, time.Now().UTC())
	report.SessionEpoch = s.clusters.SessionEpoch(clusterID)
	return report, nil
}

func (s *Service) collectFrom(ctx context.Context, clusterID string, cs kubernetes.Interface, restConfig *rest.Config, now time.Time) domain.CertHealthReport {
	thresholds := domain.DefaultCertThresholds()
	settings := s.Settings(clusterID)
	report := domain.CertHealthReport{
		ClusterID:           clusterID,
		CollectedAt:         now,
		Thresholds:          thresholds,
		Settings:            settings,
		ImportFreshnessDays: defaultImportFreshnessDays,
	}
	var scopes, missing []string
	addIssue := func(scope string, issue *domain.IncidentIssue) bool {
		if issue == nil {
			scopes = append(scopes, scope)
			return false
		}
		report.Issues = append(report.Issues, *issue)
		missing = append(missing, scope)
		return true
	}

	nodes, nodeIssue := collectNodes(ctx, cs)
	addIssue("Nodes", nodeIssue)

	kubeadm, err := isKubeadmCluster(ctx, cs)
	if err != nil {
		report.Issues = append(report.Issues, domain.IncidentIssue{Scope: "kubeadm", Code: issueCode(err), Message: err.Error()})
	}
	report.KubeadmCluster = kubeadm
	provider := ResolveProvider(nodes, kubeadm, settings.ProviderOverride)
	report.Provider = provider
	report.Distribution = provider.Distribution
	report.ManagedControlPlane = provider.ManagedControlPlane
	report.Commands = CommandsForDistribution(provider.Distribution)

	ev := &evidence{provider: provider, kubeadm: kubeadm, now: now, metrics: map[string]*NodeMetrics{}}

	ev.csrs, ev.csrIssue = collectCSRs(ctx, cs, now)
	if !addIssue("CSRs", ev.csrIssue) {
		report.CSRs = ev.csrs
	}
	ev.bindings, ev.bindingIssue = collectRotationBindings(ctx, cs, provider, kubeadm)
	if !addIssue("Rotation bindings", ev.bindingIssue) {
		report.Bindings = ev.bindings
	}
	clusterRot, kcCheck, kcIssue := collectKubeletConfig(ctx, cs, provider, kubeadm, now)
	ev.kubeletConfig = kcCheck
	if kcCheck.State != domain.CheckNotApplicable {
		addIssue("Kubelet config", kcIssue)
	}

	caRecs, caPool, caIssue := collectClusterCA(ctx, cs, clusterID, now, thresholds)
	bundleRecs, _, bundleIssue := collectCABundles(ctx, cs, clusterID, now, thresholds)
	ev.caRecords = append(caRecs, bundleRecs...)
	ev.caIssue = caIssue
	if ev.caIssue == nil {
		ev.caIssue = bundleIssue
	}
	addIssue("CA bundles", ev.caIssue)

	ev.endpoint, ev.endpointIssue = InspectAPIEndpoint(ctx, restConfig, caPool, clusterID, now, thresholds)
	addIssue("API endpoint TLS", ev.endpointIssue)

	if provider.Distribution == domain.KubeDistributionRKE2 || provider.Distribution == domain.KubeDistributionK3s {
		ev.events, ev.eventsIssue = collectExpirationEvents(ctx, cs)
		addIssue("Expiration events", ev.eventsIssue)
	}

	if settings.Prometheus != nil {
		ev.metricsConfigured = true
		m, err := CollectKubeletMetrics(ctx, serviceProxyQuery(cs, *settings.Prometheus), nodes)
		if err != nil {
			ev.metricsErr = err
			addIssue("Kubelet metrics", &domain.IncidentIssue{Scope: "metrics", Code: issueCode(err), Message: err.Error()})
		} else {
			ev.metrics = m
			scopes = append(scopes, "Kubelet metrics")
		}
	}

	report.Records = append(report.Records, ev.caRecords...)
	if ev.endpoint != nil {
		report.Records = append(report.Records, *ev.endpoint)
	}

	nodeRecords, summaries := evaluateNodes(nodes, s.importsFor(clusterID, now), ev, clusterRot, clusterID, now, thresholds)
	report.Records = append(report.Records, nodeRecords...)
	report.Nodes = summaries
	ev.nodes = summaries
	ev.records = report.Records

	report.Checks = buildChecks(ev)
	report.NodeCoverage = CoverageCounts(summaries)
	report.Dimensions = EvaluateDimensions(report.Records, summaries, report.Checks)
	report.Overall = Overall(report.Dimensions)
	report.WorstStatus = RollupStatus(currentRecords(report.Records))
	report.Findings = BuildFindings(report, nodeDetailsFromAPI(nodes))
	report.Coverage = coverageFrom(scopes, missing, now)
	return report
}

// evaluateNodes merges every per-node source and judges each node.
func evaluateNodes(nodes []corev1.Node, imports map[string]nodeImportState, ev *evidence, clusterRot *domain.RotationConfig, clusterID string, now time.Time, thresholds domain.CertThresholds) ([]domain.CertRecord, []domain.NodeCertSummary) {
	names := make([]string, 0, len(nodes))
	for _, n := range nodes {
		names = append(names, n.Name)
	}
	display := DisplayNames(names)
	events := map[string]NodeExpirationEvent{}
	for _, e := range ev.events {
		events[e.Node] = e
	}

	var records []domain.CertRecord
	var out []domain.NodeCertSummary
	for _, node := range nodes {
		name := node.Name
		role := nodeRole(node)
		sum := domain.NodeCertSummary{
			NodeName:       name,
			DisplayName:    display[name],
			Role:           role,
			KubeletVersion: node.Status.NodeInfo.KubeletVersion,
			AccessState:    domain.NodeAccessNotConfigured,
			RotationConfig: clusterRot,
		}

		var nodeRecs []domain.CertRecord
		imp, hasImport := imports[name]
		if hasImport {
			nodeRecs = append(nodeRecs, imp.Records...)
			if imp.Rotation.Source != "" {
				rot := imp.Rotation
				sum.RotationConfig = &rot
			}
		}
		if e, ok := events[name]; ok {
			nodeRecs = append(nodeRecs, eventRecords(e, clusterID, now, thresholds)...)
		}
		m := ev.metrics[name]
		if rec := metricsRecord(name, m, clusterID, now, thresholds); rec != nil {
			nodeRecs = append(nodeRecs, *rec)
		}
		for i := range nodeRecs {
			nodeRecs[i].Node = name
			nodeRecs[i].NodeRole = role
		}
		records = append(records, nodeRecs...)

		client := pickKubeletClient(nodeRecs)
		sum.KubeletClient = client

		if virtual, why := isVirtualNode(node.Labels); virtual {
			sum.Coverage = domain.NodeCoverageNotApplicable
			sum.CoverageReason = why
			sum.ControlPlane = domain.NodeCoverageNotApplicable
			sum.Rotation = domain.NodeRotation{State: domain.RotationNotApplicable, Reason: why}
			out = append(out, sum)
			continue
		}

		switch {
		case client != nil && client.Freshness == domain.FreshnessFresh && client.NotAfter != nil:
			sum.Coverage = domain.NodeCoverageChecked
			sum.CoverageReason = "kubelet client certificate from " + client.Provenance
		case client != nil:
			sum.Coverage = domain.NodeCoverageStale
			sum.CoverageReason = "only stale data: " + client.Reason
		default:
			sum.Coverage = domain.NodeCoverageUnchecked
			sum.CoverageReason = "no kubelet client certificate data; run the node command and paste the output"
		}
		switch {
		case client != nil && client.Source == domain.CertSourceImported && client.Freshness == domain.FreshnessFresh:
			sum.AccessState = domain.NodeAccessImported
		case client != nil && client.Source == domain.CertSourceImported:
			sum.AccessState = domain.NodeAccessStaleImport
		case client != nil:
			sum.AccessState = domain.NodeAccessAPIOnly
		}

		sum.ControlPlane = domain.NodeCoverageNotApplicable
		if role == "control-plane" && !ev.provider.ManagedControlPlane {
			sum.ControlPlane, sum.ControlPlaneSource, sum.ControlPlaneAt = controlPlaneCoverage(nodeRecs)
		}

		sum.Rotation = RotationForNode(RotationInput{
			Provider:   ev.provider,
			Node:       name,
			CSRs:       ev.csrs,
			CSRsListed: ev.csrIssue == nil,
			Client:     client,
			Metrics:    m,
			Config:     sum.RotationConfig,
			Now:        now,
		})
		sum.Advisory = rancherAdvisory(ev.provider, sum.Rotation)
		out = append(out, sum)
	}
	sortNodes(out)
	return records, out
}

// pickKubeletClient prefers fresh evidence, then the most recent observation.
func pickKubeletClient(recs []domain.CertRecord) *domain.CertRecord {
	var best *domain.CertRecord
	for i := range recs {
		r := &recs[i]
		if r.Type != domain.CertTypeKubeletClient {
			continue
		}
		if best == nil {
			best = r
			continue
		}
		rFresh := r.Freshness == domain.FreshnessFresh && r.NotAfter != nil
		bFresh := best.Freshness == domain.FreshnessFresh && best.NotAfter != nil
		if (rFresh && !bFresh) || (rFresh == bFresh && r.CollectedAt.After(best.CollectedAt)) {
			best = r
		}
	}
	if best == nil {
		return nil
	}
	cp := *best
	return &cp
}

// controlPlaneCoverage counts only full pasted checks: an expiration event
// lists just the certificates that are expiring, not the whole set.
func controlPlaneCoverage(recs []domain.CertRecord) (domain.NodeCoverage, domain.CertSource, *time.Time) {
	state := domain.NodeCoverageUnchecked
	var at *time.Time
	for _, r := range recs {
		switch r.Type {
		case domain.CertTypeKubeadmControlPlane, domain.CertTypeKubeadmCA, domain.CertTypeRancherComponent, domain.CertTypeRancherCA:
		default:
			continue
		}
		if r.Source != domain.CertSourceImported {
			continue
		}
		t := r.CollectedAt
		at = &t
		if r.Freshness == domain.FreshnessFresh {
			return domain.NodeCoverageChecked, r.Source, at
		}
		state = domain.NodeCoverageStale
	}
	if state == domain.NodeCoverageStale {
		return state, domain.CertSourceImported, at
	}
	return state, "", nil
}

func nodeDetailsFromAPI(nodes []corev1.Node) []domain.NodeDetail {
	out := make([]domain.NodeDetail, 0, len(nodes))
	for _, node := range nodes {
		d := domain.NodeDetail{Name: node.Name}
		for _, c := range node.Status.Conditions {
			if c.Type == corev1.NodeReady {
				d.Ready = c.Status == corev1.ConditionTrue
			}
			d.Conditions = append(d.Conditions, domain.Condition{
				Type:    string(c.Type),
				Status:  string(c.Status),
				Reason:  c.Reason,
				Message: c.Message,
			})
		}
		out = append(out, d)
	}
	return out
}

func coverageFrom(scopes, missing []string, now time.Time) domain.IncidentCoverage {
	state := domain.CoverageComplete
	if len(missing) > 0 {
		state = domain.CoveragePartial
	}
	return domain.IncidentCoverage{
		State:      state,
		ObservedAt: now,
		Scopes:     scopes,
		Missing:    missing,
	}
}

// ImportedKubeletClient returns a fresh imported kubelet client cert for one node.
func (s *Service) ImportedKubeletClient(clusterID, nodeName string) *domain.CertRecord {
	st, ok := s.importsFor(clusterID, time.Now().UTC())[nodeName]
	if !ok {
		return nil
	}
	for _, rec := range st.Records {
		if rec.Type == domain.CertTypeKubeletClient && rec.NotAfter != nil && rec.Freshness == domain.FreshnessFresh {
			copy := rec
			return &copy
		}
	}
	return nil
}

// CSRsForNode returns CSR rows for incident enrichment.
func (s *Service) CSRsForNode(ctx context.Context, clusterID, nodeName string) ([]domain.CSRRecord, error) {
	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return nil, err
	}
	csrs, issue := collectCSRs(ctx, client.Clientset, time.Now().UTC())
	if issue != nil {
		return nil, nil
	}
	var out []domain.CSRRecord
	for _, csr := range csrs {
		if csr.NodeName == nodeName {
			out = append(out, csr)
		}
	}
	return out, nil
}
