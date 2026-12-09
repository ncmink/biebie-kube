package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/incident"
	"biebie-kube/internal/mcp/authz"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/resources"
)

type clusterSummaryParams struct {
	ClusterID string `json:"clusterId"`
}

type nodeCapacityParams struct {
	ClusterID string `json:"clusterId"`
	NodeName  string `json:"nodeName,omitempty"`
}

func (s *Service) getClusterSummary(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	var p clusterSummaryParams
	if err := json.Unmarshal(raw, &p); err != nil || p.ClusterID == "" {
		return fail(contract.ErrInvalidInput, "invalid params")
	}
	if p.ClusterID != rec.ClusterID {
		return fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}

	evaluated, scopeMeta, withheld := s.summaryNamespaces(rec)
	payload := export.ClusterSummaryResult{
		SchemaVersion:  domain.McpSchemaVersion,
		ClusterID:      rec.ClusterID,
		NamespaceScope: scopeMeta,
		Workloads:      map[string]export.HealthRollup{},
		Coverage: export.CoverageEnvelope{
			State:    "complete",
			Withheld: withheld,
		},
		ObservedAt:     time.Now().UTC(),
		AccountingNote: resources.CapacityAccountingNotes,
	}
	if s.repo != nil {
		if c, err := s.repo.Get(rec.ClusterID); err == nil {
			payload.Environment = string(c.EnvironmentKind)
		}
	}
	if s.clusters != nil {
		payload.SessionEpoch = rec.SessionEpoch
		if client, err := s.clusters.Client(rec.ClusterID); err == nil {
			payload.ServerVersion = client.ServerVersion
		}
	}

	if authz.AuthorizeKind(rec, domain.KindNode) == nil && rec.ClusterScopedReads() {
		if nodes, err := s.resources.ListNodes(ctx, rec.ClusterID); err == nil {
			sec := export.SummaryNodesSection{Total: len(nodes)}
			for _, n := range nodes {
				if resources.NodeReady(n) {
					sec.Ready++
				}
			}
			payload.Nodes = &sec
		}
	} else {
		withheld = append(withheld, export.CoverageWithheld{Scope: "nodes", Code: contract.ErrWithheldByGrant})
	}

	for _, wk := range summaryWorkloadKinds() {
		if authz.AuthorizeKind(rec, wk.kind) != nil {
			withheld = append(withheld, export.CoverageWithheld{Scope: string(wk.kind), Code: contract.ErrWithheldByGrant})
			continue
		}
		rollup, partial := s.countWorkloadHealth(ctx, rec, wk.kind, evaluated, scopeMeta.Mode == "all")
		if partial {
			payload.Coverage.State = "partial"
		}
		payload.Workloads[wk.key] = rollup
	}

	if rec.HasPermission(domain.PermMetrics) && authz.AuthorizeKind(rec, domain.KindPod) == nil {
		pm, partial := s.aggregatePodMetrics(ctx, rec, evaluated)
		payload.PodMetrics = pm
		if partial {
			payload.Coverage.State = "partial"
		}
	} else {
		withheld = append(withheld, export.CoverageWithheld{Scope: "podMetrics", Code: contract.ErrWithheldByGrant})
	}

	if rec.HasPermission(domain.PermEventsRead) {
		allow := func(kind, ns string) bool {
			id, err := authz.NormalizeResource(strings.ToLower(kind))
			if err != nil {
				return false
			}
			if authz.AuthorizeKind(rec, id.Kind) != nil {
				return false
			}
			if id.Kind == domain.KindNode {
				return rec.ClusterScopedReads()
			}
			return ns != "" && rec.NamespaceAllowed(ns)
		}
		warnNS := evaluated
		if rec.AllNamespaces {
			warnNS = []string{domain.AllNamespaces}
		}
		count, complete, err := s.resources.WarningCountScoped(ctx, rec.ClusterID, warnNS, allow)
		if err == nil {
			payload.RecentWarnings = &export.SummaryWarningCount{
				Count: count,
				Scope: "authorized_subjects_only",
			}
			if !complete {
				payload.RecentWarnings.Partial = true
				payload.Coverage.State = "partial"
			}
		}
	} else if rec.HasPermission(domain.PermEvents) {
		withheld = append(withheld, export.CoverageWithheld{Scope: "recentWarnings", Code: contract.ErrWithheldByGrant})
	}

	if len(withheld) > 0 && payload.Coverage.State == "complete" {
		payload.Coverage.State = "partial"
	}
	payload.Coverage.Withheld = dedupeWithheld(withheld)
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}
	return success(payload)
}

func (s *Service) getNodeCapacity(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	if err := authz.AuthorizeNodeCapacity(rec); err != nil {
		return fail(contract.ErrForbiddenScope, err.Error())
	}
	var p nodeCapacityParams
	if err := json.Unmarshal(raw, &p); err != nil || p.ClusterID == "" {
		return fail(contract.ErrInvalidInput, "invalid params")
	}
	if p.ClusterID != rec.ClusterID {
		return fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	if p.NodeName != "" && (len(p.NodeName) > 253 || strings.TrimSpace(p.NodeName) != p.NodeName) {
		return fail(contract.ErrInvalidInput, "invalid nodeName")
	}

	nodes, err := s.resources.ListNodes(ctx, rec.ClusterID)
	if err != nil {
		return failErr(err)
	}
	if p.NodeName != "" {
		filtered := nodes[:0]
		for _, n := range nodes {
			if n.Name == p.NodeName {
				filtered = append(filtered, n)
				break
			}
		}
		if len(filtered) == 0 {
			return fail(contract.ErrInvalidInput, "node not found")
		}
		nodes = filtered
	}

	pods, podsComplete, err := s.resources.ListPodsClusterAccounting(ctx, rec.ClusterID)
	if err != nil {
		return failErr(err)
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}

	snap := resources.BuildNodeCapacitySnapshot(nodes, pods, nil, podsComplete)
	reqAcct := "complete"
	covState := "complete"
	if !podsComplete {
		reqAcct = "incomplete"
		covState = "partial"
	}

	items := make([]export.ExportNodeCapacity, 0, len(snap.Nodes))
	for _, n := range snap.Nodes {
		items = append(items, exportNodeCapacity(n))
	}

	var unsched, unschedGPU *int
	if rec.AllNamespaces && authz.AuthorizeKind(rec, domain.KindPod) == nil {
		v := snap.UnscheduledPods
		unsched = &v
		if snap.UnscheduledGPUPods > 0 {
			g := snap.UnscheduledGPUPods
			unschedGPU = &g
		}
	}

	payload := export.NodeCapacityResult{
		SchemaVersion:      domain.McpSchemaVersion,
		ClusterID:          rec.ClusterID,
		SessionEpoch:       rec.SessionEpoch,
		Items:              items,
		UnscheduledPods:    unsched,
		UnscheduledGPUPods: unschedGPU,
		Coverage: export.CoverageEnvelope{
			State:    covState,
			Withheld: withheldNodeCapacityUnsched(rec),
		},
		ObservedAt:        time.Now().UTC(),
		AccountingNote:    resources.CapacityAccountingNotes,
		RequestAccounting: reqAcct,
		NodeUsageMetrics:  export.NodeUsageNotExposed,
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}
	return success(payload)
}

func exportNodeCapacity(n domain.NodeCapacity) export.ExportNodeCapacity {
	out := export.ExportNodeCapacity{
		Name:                   n.Name,
		Ready:                  n.Ready,
		Cordoned:               n.Cordoned,
		CPUAllocatableMilli:    n.CPUAllocatableMilli,
		CPURequestMilli:        n.CPURequestMilli,
		CPULimitMilli:          n.CPULimitMilli,
		MemoryAllocatableBytes: n.MemoryAllocatableBytes,
		MemoryRequestBytes:     n.MemoryRequestBytes,
		MemoryLimitBytes:       n.MemoryLimitBytes,
		PodsUsed:               n.PodsUsed,
		MaxPods:                n.MaxPods,
	}
	for _, g := range n.GPU {
		out.Accelerators = append(out.Accelerators, export.ExportAccelerator{
			Name: g.Name, Allocatable: g.Allocatable, Requested: g.Requested,
		})
	}
	return out
}

func withheldNodeCapacityUnsched(rec *grant.Record) []export.CoverageWithheld {
	if rec.AllNamespaces && authz.AuthorizeKind(rec, domain.KindPod) == nil {
		return nil
	}
	return []export.CoverageWithheld{{Scope: "unscheduledPods", Code: contract.ErrWithheldByGrant}}
}

type workloadKind struct {
	kind domain.Kind
	key  string
}

func summaryWorkloadKinds() []workloadKind {
	return []workloadKind{
		{domain.KindPod, "pods"},
		{domain.KindDeployment, "deployments"},
		{domain.KindStatefulSet, "statefulsets"},
		{domain.KindDaemonSet, "daemonsets"},
		{domain.KindJob, "jobs"},
		{domain.KindCronJob, "cronjobs"},
	}
}

func (s *Service) summaryNamespaces(rec *grant.Record) ([]string, export.SummaryNamespaceScope, []export.CoverageWithheld) {
	var withheld []export.CoverageWithheld
	if rec.AllNamespaces {
		return []string{domain.AllNamespaces}, export.SummaryNamespaceScope{
			Mode: "all", EvaluatedCount: 0,
		}, withheld
	}
	ns := sortedKeys(rec.Namespaces)
	scope := export.SummaryNamespaceScope{
		Mode:                  "explicit",
		GrantedNamespaceCount: len(ns),
		EvaluatedCount:        len(ns),
	}
	if len(ns) > export.MaxEvaluatedNamespaces {
		withheld = append(withheld, export.CoverageWithheld{
			Scope: "namespaceEvaluation",
			Code:  "partial",
		})
		ns = ns[:export.MaxEvaluatedNamespaces]
		scope.EvaluatedCount = export.MaxEvaluatedNamespaces
	}
	scope.EvaluatedNamespaces = ns
	return ns, scope, withheld
}

func (s *Service) countWorkloadHealth(
	ctx context.Context,
	rec *grant.Record,
	kind domain.Kind,
	namespaces []string,
	allNs bool,
) (export.HealthRollup, bool) {
	info, ok := s.clusters.LookupKind(rec.ClusterID, kind)
	if !ok {
		return rollupPages(nil), true
	}
	scopes := namespaces
	budgetScope := "per_namespace"
	if allNs {
		scopes = []string{domain.AllNamespaces}
		budgetScope = "cluster_wide"
	}
	pages := make([]summaryPage, 0, len(scopes))
	for _, ns := range scopes {
		objs, cont, err := s.resources.PageList(ctx, rec.ClusterID, kind, resources.PageListOptions{
			Namespace: ns, Limit: summaryScanBudget,
		})
		page := summaryPage{failed: err != nil, more: cont != ""}
		for _, obj := range objs {
			page.rows = append(page.rows, resources.Row(info, obj))
		}
		pages = append(pages, page)
	}
	rollup := rollupPages(pages)
	rollup.Budget.Scope = budgetScope
	return rollup, !rollup.Exact
}

// summaryScanBudget caps each list: one page per kind per namespace scope,
// or a single cluster-wide page per kind for all-namespace grants. Exact
// totals beyond it are not fetched; the rollup reports a lower bound instead.
const summaryScanBudget = 100

type summaryPage struct {
	rows   []domain.ResourceRow
	more   bool
	failed bool
}

// rollupPages counts what was scanned and says how much that count proves.
// A failed list is incomplete evidence, never zero objects.
func rollupPages(pages []summaryPage) export.HealthRollup {
	var rows []domain.ResourceRow
	more, failed := false, len(pages) == 0
	for _, p := range pages {
		rows = append(rows, p.rows...)
		more = more || p.more
		failed = failed || p.failed
	}
	c := resources.CountHealthRows(rows)
	out := export.HealthRollup{
		Total: c.Total, Scanned: len(rows), LowerBound: len(rows),
		ScanBudget: summaryScanBudget,
		Budget: export.RollupBudget{
			LimitPerList: summaryScanBudget, Scope: "per_namespace",
			Lists: len(pages), MaxObjects: len(pages) * summaryScanBudget,
		},
		Healthy: c.Healthy, Progressing: c.Progressing,
		Warning: c.Warning, Critical: c.Critical, Unknown: c.Unknown,
	}
	switch {
	case failed:
		out.Collection, out.CountSemantics = "incomplete", "incomplete"
		out.RemainingPages = more
		out.Truncated = more
	case more:
		out.Collection, out.CountSemantics = "truncated", "lower_bound"
		out.RemainingPages, out.Truncated = true, true
	default:
		total := len(rows)
		out.Collection, out.CountSemantics = "complete", "exact"
		out.Exact, out.ExactTotal = true, &total
	}
	return out
}

func (s *Service) aggregatePodMetrics(
	ctx context.Context,
	rec *grant.Record,
	namespaces []string,
) (*export.SummaryPodMetrics, bool) {
	var cpu, mem int64
	partial := false
	sampled := 0
	if len(namespaces) == 1 && namespaces[0] == domain.AllNamespaces {
		samples, state, err := s.resources.PodMetricsForNamespace(ctx, rec.ClusterID, metav1.NamespaceAll, "", func(nspace, _ string) bool {
			return rec.NamespaceAllowed(nspace) || rec.AllNamespaces
		})
		if err != nil || state == "unavailable" || len(samples) == 0 {
			return &export.SummaryPodMetrics{MetricsState: "unavailable"}, partial
		}
		var cpu, mem int64
		for _, sm := range samples {
			if !rec.NamespaceAllowed(sm.Namespace) && !rec.AllNamespaces {
				continue
			}
			if sm.CPUUsed != nil {
				cpu += *sm.CPUUsed
			}
			if sm.MemUsed != nil {
				mem += *sm.MemUsed
			}
		}
		out := &export.SummaryPodMetrics{MetricsState: "available", SampledNamespaces: 1}
		if cpu > 0 {
			out.CPUUsedMilli = &cpu
		}
		if mem > 0 {
			out.MemoryUsedBytes = &mem
		}
		return out, partial
	}
	for _, ns := range namespaces {
		samples, state, err := s.resources.PodMetricsForNamespace(ctx, rec.ClusterID, ns, "", func(nspace, _ string) bool {
			return rec.NamespaceAllowed(nspace)
		})
		if err != nil || state == "unavailable" {
			continue
		}
		sampled++
		for _, sm := range samples {
			if sm.CPUUsed != nil {
				cpu += *sm.CPUUsed
			}
			if sm.MemUsed != nil {
				mem += *sm.MemUsed
			}
		}
	}
	out := &export.SummaryPodMetrics{
		MetricsState:      "unavailable",
		SampledNamespaces: sampled,
	}
	if sampled == 0 {
		return out, partial
	}
	out.MetricsState = "available"
	if cpu > 0 {
		out.CPUUsedMilli = &cpu
	}
	if mem > 0 {
		out.MemoryUsedBytes = &mem
	}
	return out, partial
}
