package incident

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"biebie-kube/internal/certhealth"
	"biebie-kube/internal/cluster"
	"biebie-kube/internal/domain"
	"biebie-kube/internal/resources"
)

// Service builds evidence-based incident reports.
type Service struct {
	clusters  *cluster.Manager
	resources *resources.Service
	certs     *certhealth.Service
}

// NewService wires the incident analyser.
func NewService(clusters *cluster.Manager, resources *resources.Service, certs *certhealth.Service) *Service {
	return &Service{clusters: clusters, resources: resources, certs: certs}
}

// Explain collects evidence and runs deterministic rules for one resource.
func (s *Service) Explain(ctx context.Context, clusterID string, ref domain.ResourceRef) (domain.IncidentReport, error) {
	return s.explain(ctx, clusterID, ref, Scope{})
}

// ExplainScoped is Explain with export scope limits.
func (s *Service) ExplainScoped(ctx context.Context, clusterID string, ref domain.ResourceRef, scope Scope) (domain.IncidentReport, error) {
	return s.explain(ctx, clusterID, ref, scope)
}

func (s *Service) explain(ctx context.Context, clusterID string, ref domain.ResourceRef, scope Scope) (domain.IncidentReport, error) {
	if !scope.alive() {
		return domain.IncidentReport{}, ErrGrantNoLongerValid
	}
	obj, err := s.resources.Get(ctx, clusterID, ref)
	if err != nil {
		return domain.IncidentReport{}, err
	}

	bundle := EvidenceBundle{
		RootRef: ref,
		RootUID: string(obj.GetUID()),
	}

	switch ref.Kind {
	case domain.KindPod:
		s.collectPod(ctx, clusterID, ref, scope, &bundle)
	case domain.KindNode:
		s.collectNode(ctx, clusterID, ref, scope, &bundle)
	default:
		if supportedWorkload(ref.Kind) {
			s.collectWorkload(ctx, clusterID, ref, scope, &bundle)
		} else {
			bundle.noteUnsupported("Explain Why is not implemented for this kind yet")
		}
	}
	if !scope.alive() {
		return domain.IncidentReport{}, ErrGrantNoLongerValid
	}

	// A node has its own event read, filtered by involvedObject.kind, because
	// the shared helper matches on name alone. Only run the shared event reader
	// for supported namespaced workloads so unsupported or cluster-scoped kinds
	// never trigger a cluster-wide Events("") query.
	if ref.Kind != domain.KindNode && supportedWorkload(ref.Kind) {
		s.collectEvents(ctx, clusterID, ref, scope, &bundle)
	}

	findings := Analyze(bundle)
	if supportedWorkload(ref.Kind) && ref.Kind != domain.KindPod && ref.Kind != domain.KindNode {
		findings = append(findings, s.analyzeRelatedPods(ctx, clusterID, scope, &bundle)...)
		findings = sortFindings(findings)
	}
	if !scope.alive() {
		return domain.IncidentReport{}, ErrGrantNoLongerValid
	}

	return domain.IncidentReport{
		ReportID:     "report_" + uuid.NewString(),
		ClusterID:    clusterID,
		SessionEpoch: s.clusters.SessionEpoch(clusterID),
		RootRef:      ref,
		RootUID:      bundle.RootUID,
		CollectedAt:  time.Now().UTC(),
		Coverage:     coverageFrom(bundle),
		Findings:     findings,
		Issues:       bundle.Issues,
	}, nil
}

func (s *Service) collectPod(ctx context.Context, clusterID string, ref domain.ResourceRef, scope Scope, bundle *EvidenceBundle) {
	detail, err := s.resources.PodDetail(ctx, clusterID, ref.Namespace, ref.Name)
	if err != nil {
		bundle.noteMissing(SourcePodState)
		bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
			Scope: "pod", Code: issueCode(err), Message: err.Error(),
		})
		return
	}
	bundle.Pod = &detail
	bundle.noteScope(SourcePodState)
	bundle.noteScope("Container state")
	recordContainerEvidence(ref, bundle.RootUID, detail, bundle)
	if detail.Status != "Pending" {
		switch {
		case !scope.allowMetrics():
			if scope.restricted() {
				bundle.noteWithheld(SourcePodMetrics)
			}
		default:
			s.collectRootPodMetrics(ctx, clusterID, ref, scope, bundle)
		}
		return
	}
	if detail.Node != "" {
		// Scheduler capacity explains why a Pod has no Node; a bound Pod
		// is pending for another reason.
		bundle.noteNotApplicable(SourceNodeCapacity)
		return
	}
	switch {
	case scope.restricted() && !scope.allowNodeCapacity():
		bundle.noteWithheld(SourceNodeCapacity)
	case scope.restricted():
		s.collectGrantedCapacity(ctx, clusterID, scope, bundle)
	case scope.NamespaceScoped:
		bundle.noteMissing(SourceNodeCapacity)
	default:
		if overview, err := s.resources.Overview(ctx, clusterID); err == nil && len(overview.NodeCapacity) > 0 {
			bundle.NodeCapacity = overview.NodeCapacity
			bundle.noteScope(SourceNodeCapacity)
		}
	}
}

// collectGrantedCapacity reads the same bounded scheduler accounting as
// get_node_capacity. It never calls Overview and never reads live usage.
func (s *Service) collectGrantedCapacity(ctx context.Context, clusterID string, scope Scope, bundle *EvidenceBundle) {
	if !scope.alive() {
		bundle.noteNotCollected(SourceNodeCapacity)
		return
	}
	nodes, err := s.resources.ListNodes(ctx, clusterID)
	if err == nil && scope.alive() {
		var pods []corev1.Pod
		var complete bool
		pods, complete, err = s.resources.ListPodsClusterAccounting(ctx, clusterID)
		if err == nil {
			snap := resources.BuildNodeCapacitySnapshot(nodes, pods, nil, complete)
			bundle.NodeCapacity = snap.Nodes
			if complete {
				bundle.noteScope(SourceNodeCapacity)
			} else {
				bundle.notePartial(SourceNodeCapacity)
			}
			return
		}
	}
	if err == nil {
		bundle.noteNotCollected(SourceNodeCapacity)
		return
	}
	bundle.noteMissing(SourceNodeCapacity)
	bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
		Scope: "capacity", Code: issueCode(err), Message: err.Error(),
	})
}

// stuckPodEventSample caps how many stuck pods have their events read.
// The rest are still counted; only the event text is sampled.
const stuckPodEventSample = 10

func (s *Service) collectNode(ctx context.Context, clusterID string, ref domain.ResourceRef, scope Scope, bundle *EvidenceBundle) {
	maxPods := 0
	detail, err := s.resources.NodeDetail(ctx, clusterID, ref.Name)
	if err != nil {
		bundle.noteMissing(SourceNodeState)
		bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
			Scope: "node", Code: issueCode(err), Message: err.Error(),
		})
	} else {
		bundle.Node = &detail
		maxPods = detail.MaxPods
		bundle.noteScope(SourceNodeState)
		bundle.noteScope("Node conditions")
		recordNodeConditions(ref, bundle.RootUID, detail, bundle)
	}

	// The pods on a node span namespaces, and so do their counts. Reading
	// them needs pod permission in every namespace, not node permission.
	if !scope.allowPodsAcrossNamespaces() {
		bundle.noteWithheld(SourcePodsOnNode)
	} else if scope.alive() {
		pods, err := s.resources.NodePods(ctx, clusterID, ref.Name, maxPods)
		if err != nil {
			bundle.noteMissing(SourcePodsOnNode)
			bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
				Scope: "pods", Code: issueCode(err), Message: err.Error(),
			})
		} else {
			bundle.NodePods = &pods
			bundle.noteScope(SourcePodsOnNode)
			if len(pods.Agents) > 0 {
				bundle.noteScope("Network agent pods")
			}
			if scope.allowEvents() {
				s.collectStuckPodEvents(ctx, clusterID, pods.Stuck, scope, bundle)
			} else if len(pods.Stuck) > 0 {
				bundle.noteWithheld(SourcePodEvents)
			}
		}
	}

	if !scope.allowCertHealth() {
		bundle.noteWithheld(SourceCertificateState)
	} else if s.certs != nil && scope.alive() {
		if csrs, err := s.certs.CSRsForNode(ctx, clusterID, ref.Name); err == nil && len(csrs) > 0 {
			bundle.CertCSRs = csrs
			bundle.noteScope("Certificate signing requests")
		}
		if client := s.certs.ImportedKubeletClient(clusterID, ref.Name); client != nil {
			bundle.CertClient = client
			bundle.noteScope("Imported kubelet client certificate")
		}
	}

	if !scope.allowEvents() {
		bundle.noteWithheld(SourceEvents)
		return
	}
	if !scope.alive() {
		return
	}
	events, err := s.resources.NodeEvents(ctx, clusterID, ref.Name)
	if err != nil {
		bundle.noteMissing(SourceEvents)
		bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
			Scope: "events", Code: issueCode(err), Message: err.Error(),
		})
		return
	}
	if scope.restricted() {
		events = eventsAbout(events, "Node", ref.Name)
	}
	bundle.Events = events
	bundle.EventsOK = true
	bundle.noteScope(SourceEvents)
	recordWarningEvidence(bundle, events)
}

func (s *Service) collectStuckPodEvents(ctx context.Context, clusterID string, stuck []domain.NodeStuckPod, scope Scope, bundle *EvidenceBundle) {
	if len(stuck) == 0 {
		return
	}
	sample := stuck
	if len(sample) > stuckPodEventSample {
		sample = sample[:stuckPodEventSample]
	}
	var failed bool
	for _, pod := range sample {
		if ctx.Err() != nil || !scope.alive() {
			break
		}
		events, err := s.resources.Events(ctx, clusterID, pod.Namespace, pod.Name)
		if err != nil {
			if !failed {
				bundle.noteMissing("Pod events")
				bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
					Scope: "pod-events", Code: issueCode(err), Message: err.Error(),
				})
				failed = true
			}
			continue
		}
		if scope.restricted() {
			events = eventsAbout(events, "Pod", pod.Name)
		}
		for _, event := range events {
			if event.Type != "Warning" {
				continue
			}
			bundle.PodEvents = append(bundle.PodEvents, event)
		}
	}
	if len(bundle.PodEvents) > 0 {
		bundle.noteScope(SourcePodEvents)
		recordWarningEvidence(bundle, bundle.PodEvents)
	}
}

// apiKinds names the involvedObject.kind of each kind Explain covers. Events
// are read by object name, so an export also filters on kind: a pod that
// shares a deployment's name must not lend it its events.
var apiKinds = map[domain.Kind]string{
	domain.KindPod:                   "Pod",
	domain.KindDeployment:            "Deployment",
	domain.KindStatefulSet:           "StatefulSet",
	domain.KindDaemonSet:             "DaemonSet",
	domain.KindJob:                   "Job",
	domain.KindPersistentVolumeClaim: "PersistentVolumeClaim",
	domain.KindNode:                  "Node",
}

func eventsAbout(events []domain.EventRow, apiKind, name string) []domain.EventRow {
	want := apiKind + "/" + name
	out := make([]domain.EventRow, 0, len(events))
	for _, event := range events {
		if event.Object == want {
			out = append(out, event)
		}
	}
	return out
}

func recordNodeConditions(ref domain.ResourceRef, uid string, detail domain.NodeDetail, bundle *EvidenceBundle) {
	now := time.Now().UTC()
	for _, condition := range detail.Conditions {
		observed := now
		if condition.Since != nil {
			observed = condition.Since.UTC()
		}
		bundle.addEvidence(domain.IncidentEvidence{
			ID:          "condition." + condition.Type,
			SourceRef:   ref,
			SourceUID:   uid,
			FieldPath:   "condition." + condition.Type,
			SafeExcerpt: truncate(fmt.Sprintf("%s=%s reason=%s %s", condition.Type, condition.Status, condition.Reason, condition.Message), 240),
			ObservedAt:  observed,
		})
	}
}

func recordWarningEvidence(bundle *EvidenceBundle, events []domain.EventRow) {
	for _, event := range events {
		if event.Type != "Warning" {
			continue
		}
		bundle.addEvidence(domain.IncidentEvidence{
			ID:          "event." + event.UID,
			SourceRef:   bundle.RootRef,
			SourceUID:   bundle.RootUID,
			EventUID:    event.UID,
			FieldPath:   "event." + event.Reason,
			SafeExcerpt: truncate(event.Message, 240),
			ObservedAt:  event.LastSeen,
		})
	}
}

func (s *Service) collectWorkload(ctx context.Context, clusterID string, ref domain.ResourceRef, scope Scope, bundle *EvidenceBundle) {
	inspect, err := s.resources.InspectResource(ctx, clusterID, ref)
	if err != nil {
		bundle.noteMissing(SourceWorkloadStatus)
		bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
			Scope: "workload", Code: issueCode(err), Message: err.Error(),
		})
	} else {
		bundle.Inspect = &inspect
		bundle.noteScope(SourceWorkloadStatus)
	}
	if !scope.alive() {
		return
	}

	relatedScope := resources.RelatedScope{
		AllowKind:     scope.allowKind,
		AllNamespaces: !scope.restricted() || scope.Grant.AllNamespaces,
		Usage:         !scope.restricted(),
	}
	ownsPods := ref.Kind != domain.KindPersistentVolumeClaim
	podsReachable := ownsPods && scope.allowKind(domain.KindPod)
	if ref.Kind == domain.KindDeployment && !scope.allowKind(domain.KindReplicaSet) {
		bundle.noteWithheld(SourceReplicaSets)
		podsReachable = false
	}
	if ownsPods && !podsReachable {
		bundle.noteWithheld(SourceRelatedPods)
	}
	if ownsPods {
		switch {
		case !scope.allowMetrics():
			bundle.noteWithheld(SourcePodMetrics)
		case !podsReachable:
			bundle.noteNotApplicable(SourcePodMetrics)
		}
	}

	groups, err := s.resources.RelatedScoped(ctx, clusterID, ref, relatedScope)
	if err != nil {
		bundle.noteMissing(SourceRelatedPods)
		bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
			Scope: "related", Code: issueCode(err), Message: err.Error(),
		})
		return
	}
	bundle.Related = groups
	if podsReachable {
		bundle.noteScope(SourceRelatedPods)
		if scope.allowMetrics() {
			s.collectExplainPodMetrics(ctx, clusterID, scope, bundle)
		}
	}
}

// relatedPodSample bounds how many related pods an export-scoped Explain
// reads in detail, so one call stays inside the MCP request budget.
const relatedPodSample = 20

func (s *Service) collectRootPodMetrics(
	ctx context.Context,
	clusterID string,
	ref domain.ResourceRef,
	scope Scope,
	bundle *EvidenceBundle,
) {
	if !scope.alive() {
		bundle.noteNotCollected(SourcePodMetrics)
		return
	}
	_, state, err := s.resources.PodMetricsForNamespace(ctx, clusterID, ref.Namespace, ref.Name, nil)
	if err != nil {
		bundle.noteMissing(SourcePodMetrics)
		bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
			Scope: "metrics", Code: issueCode(err), Message: err.Error(),
		})
		return
	}
	switch state {
	case "unavailable":
		bundle.noteMetricsUnavailable(SourcePodMetrics)
	case "pending":
		bundle.noteNotApplicable(SourcePodMetrics)
	default:
		bundle.noteScope(SourcePodMetrics)
	}
}

// collectExplainPodMetrics samples live usage for related pods already
// authorized and named in the bundle. It reuses get_resource_metrics paths.
func (s *Service) collectExplainPodMetrics(
	ctx context.Context,
	clusterID string,
	scope Scope,
	bundle *EvidenceBundle,
) {
	if !scope.alive() {
		bundle.noteNotCollected(SourcePodMetrics)
		return
	}
	var targets []domain.ResourceRow
	for _, group := range bundle.Related {
		if group.Kind != domain.KindPod {
			continue
		}
		targets = append(targets, group.Rows...)
	}
	if len(targets) == 0 {
		bundle.noteNotApplicable(SourcePodMetrics)
		return
	}
	limit := relatedPodSample
	if len(targets) < limit {
		limit = len(targets)
	}
	for i := 0; i < limit; i++ {
		if !scope.alive() {
			bundle.noteNotCollected(SourcePodMetrics)
			return
		}
		row := targets[i]
		_, state, err := s.resources.PodMetricsForNamespace(ctx, clusterID, row.Namespace, row.Name, nil)
		if err != nil {
			bundle.noteMissing(SourcePodMetrics)
			bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
				Scope: "metrics", Code: issueCode(err), Message: err.Error(),
			})
			return
		}
		if state == "unavailable" {
			bundle.noteMetricsUnavailable(SourcePodMetrics)
			return
		}
	}
	if len(targets) > limit {
		bundle.notePartial(SourcePodMetrics)
		return
	}
	bundle.noteScope(SourcePodMetrics)
}

func (s *Service) analyzeRelatedPods(
	ctx context.Context,
	clusterID string,
	scope Scope,
	bundle *EvidenceBundle,
) []domain.IncidentFinding {
	if !scope.allowKind(domain.KindPod) {
		return nil
	}
	var out []domain.IncidentFinding
	read := 0
	for _, group := range bundle.Related {
		if group.Kind != domain.KindPod {
			continue
		}
		for _, row := range group.Rows {
			if ctx.Err() != nil || !scope.alive() {
				return out
			}
			if scope.restricted() && read >= relatedPodSample {
				bundle.noteMissing(SourceRelatedPods)
				return out
			}
			read++
			podRef := domain.ResourceRef{Kind: domain.KindPod, Namespace: row.Namespace, Name: row.Name}
			detail, err := s.resources.PodDetail(ctx, clusterID, row.Namespace, row.Name)
			if err != nil {
				continue
			}
			child := EvidenceBundle{RootRef: podRef, RootUID: row.UID, Pod: &detail}
			recordContainerEvidence(podRef, row.UID, detail, &child)
			for _, finding := range podRules(child) {
				finding.Summary = fmt.Sprintf("%s (pod %s)", finding.Summary, row.Name)
				finding.Facts = append([]domain.IncidentFact{fact(FactPod, row.Name)}, finding.Facts...)
				out = append(out, finding)
			}
		}
	}
	return out
}

func (s *Service) collectEvents(ctx context.Context, clusterID string, ref domain.ResourceRef, scope Scope, bundle *EvidenceBundle) {
	if !scope.allowEvents() || (scope.restricted() && ref.Namespace == "" && !scope.Grant.AllNamespaces) {
		bundle.noteWithheld(SourceEvents)
		return
	}
	if !scope.alive() {
		return
	}
	events, err := s.resources.Events(ctx, clusterID, ref.Namespace, ref.Name)
	if err != nil {
		bundle.noteMissing(SourceEvents)
		bundle.Issues = append(bundle.Issues, domain.IncidentIssue{
			Scope: "events", Code: issueCode(err), Message: err.Error(),
		})
		return
	}
	if scope.restricted() {
		events = eventsAbout(events, apiKinds[ref.Kind], ref.Name)
	}
	bundle.Events = events
	bundle.EventsOK = true
	bundle.noteScope(SourceEvents)
	recordWarningEvidence(bundle, events)
}

func recordContainerEvidence(ref domain.ResourceRef, uid string, detail domain.PodDetail, bundle *EvidenceBundle) {
	for _, container := range append(detail.Containers, detail.InitContainers...) {
		bundle.addEvidence(domain.IncidentEvidence{
			ID:        fmt.Sprintf("container.%s.state", container.Name),
			SourceRef: ref,
			SourceUID: uid,
			FieldPath: fmt.Sprintf("container.%s.state", container.Name),
			SafeExcerpt: fmt.Sprintf("state=%s restarts=%d lastTermination=%s exit=%d",
				container.State, container.RestartCount, container.LastTerminationReason, container.LastExitCode),
			ObservedAt: time.Now().UTC(),
		})
	}
}

func supportedWorkload(kind domain.Kind) bool {
	switch kind {
	case domain.KindPod, domain.KindNode, domain.KindDeployment, domain.KindStatefulSet, domain.KindDaemonSet,
		domain.KindJob, domain.KindPersistentVolumeClaim:
		return true
	default:
		return false
	}
}

// issueCode classifies a read failure into a fixed vocabulary. The original
// message stays inside the desktop.
func issueCode(err error) string {
	switch {
	case apierrors.IsForbidden(err):
		return "forbidden"
	case apierrors.IsUnauthorized(err):
		return "unauthorized"
	case apierrors.IsNotFound(err):
		return "not_found"
	case apierrors.IsTimeout(err), apierrors.IsServerTimeout(err), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case apierrors.IsTooManyRequests(err):
		return "rate_limited"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "forbidden"):
		return "forbidden"
	case strings.Contains(msg, "unauthorized"):
		return "unauthorized"
	default:
		return "unavailable"
	}
}

func truncate(text string, max int) string {
	text = strings.TrimSpace(text)
	if len(text) <= max {
		return text
	}
	return text[:max-1] + "…"
}
