package mcp

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/incident"
	"biebie-kube/internal/mcp/authz"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/resources"
)

const relatedTraversalMax = 200

type eventsParams struct {
	ClusterID    string `json:"clusterId"`
	Kind         string `json:"kind"`
	Namespace    string `json:"namespace"`
	Name         string `json:"name"`
	ExpectedUID  string `json:"expectedUid,omitempty"`
	WarningsOnly bool   `json:"warningsOnly,omitempty"`
	Limit        int    `json:"limit,omitempty"`
	Cursor       string `json:"cursor,omitempty"`
}

type metricsParams struct {
	ClusterID string `json:"clusterId"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name,omitempty"`
}

func (s *Service) getRelatedResources(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	ref, resp := s.parseRef(rec, raw)
	if !resp.OK {
		return resp
	}
	obj, err := s.resources.Get(ctx, rec.ClusterID, ref)
	if err != nil {
		return failErr(err)
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}
	var p refParams
	_ = json.Unmarshal(raw, &p)
	if p.ExpectedUID != "" && string(obj.GetUID()) != p.ExpectedUID {
		return fail(contract.ErrResourceIdentityMismatch, "object uid changed")
	}

	scope := s.relatedScope(rec)
	groups, err := s.resources.RelatedScoped(ctx, rec.ClusterID, ref, scope)
	if err != nil {
		return failErr(err)
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}
	if resp := s.verifySubjectUID(ctx, rec, ref, p.ExpectedUID); !resp.OK {
		return resp
	}

	projScope := s.projectionScope(rec)
	infoLookup := func(kind domain.Kind) (domain.KindInfo, bool) {
		return s.clusters.LookupKind(rec.ClusterID, kind)
	}
	withheld := relatedWithheldForRef(rec, ref.Kind)
	partial := false
	if ref.Kind == domain.KindNode && !rec.AllNamespaces {
		partial = true
		withheld = append(withheld, export.CoverageWithheld{Scope: "pods_other_namespaces", Code: contract.ErrWithheldByGrant})
	}

	var outGroups []export.RelatedExportGroup
	total := 0
	truncated := false
	for _, g := range groups {
		if authz.AuthorizeKind(rec, g.Kind) != nil {
			withheld = append(withheld, export.CoverageWithheld{
				Scope: string(g.Kind),
				Code:  contract.ErrWithheldByGrant,
			})
			continue
		}
		info, ok := infoLookup(g.Kind)
		if !ok {
			continue
		}
		evidence := export.RelatedEvidence(g.Title)
		var items []export.ResourceSummary
		for _, row := range g.Rows {
			if total >= relatedTraversalMax {
				truncated = true
				break
			}
			if g.Namespaced && row.Namespace != "" && !rec.NamespaceAllowed(row.Namespace) {
				partial = true
				continue
			}
			childRef := domain.ResourceRef{Kind: g.Kind, Namespace: row.Namespace, Name: row.Name}
			child, err := s.resources.Get(ctx, rec.ClusterID, childRef)
			if err != nil {
				continue
			}
			items = append(items, export.SummaryFromObjectScoped(info, child, projScope))
			total++
		}
		if len(items) == 0 {
			continue
		}
		outGroups = append(outGroups, export.RelatedExportGroup{
			Kind:         string(g.Kind),
			Title:        g.Title,
			Evidence:     evidence,
			Relationship: evidence,
			Items:        items,
			Truncated:    g.Truncated || truncated,
			Namespaced:   g.Namespaced,
		})
		if truncated {
			break
		}
	}

	state := "complete"
	if partial || len(withheld) > 0 {
		state = "partial"
	}
	if truncated {
		state = "partial"
	}
	withheld = dedupeWithheld(withheld)
	payload := export.RelatedResourcesResult{
		SchemaVersion: domain.McpSchemaVersion,
		ClusterID:     rec.ClusterID,
		Subject: export.SubjectRef{
			Kind:      string(ref.Kind),
			Namespace: ref.Namespace,
			Name:      ref.Name,
			UID:       string(obj.GetUID()),
		},
		Groups: outGroups,
		Coverage: export.CoverageEnvelope{
			State:    state,
			Withheld: withheld,
			Limits: &export.CoverageLimitsNote{
				MaxItems:       relatedTraversalMax,
				MaxResultBytes: maxResultBytes,
			},
		},
		ObservedAt: time.Now().UTC(),
	}
	return success(payload)
}

func (s *Service) getResourceEvents(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	if err := authz.AuthorizeEventsRead(rec); err != nil {
		return fail(contract.ErrForbiddenScope, err.Error())
	}
	var p eventsParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fail(contract.ErrInvalidInput, "invalid params")
	}
	if p.ClusterID != rec.ClusterID {
		return fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	limit, err := effectivePageLimit(p.Limit)
	if err != nil {
		return fail(contract.ErrInvalidInput, "invalid limit")
	}
	ref, resp := s.parseRef(rec, raw)
	if !resp.OK {
		return resp
	}
	subject, err := s.resources.Get(ctx, rec.ClusterID, ref)
	if err != nil {
		return failErr(err)
	}
	resolvedUID := string(subject.GetUID())
	if p.ExpectedUID != "" && resolvedUID != p.ExpectedUID {
		return fail(contract.ErrResourceIdentityMismatch, "object uid changed")
	}
	rows, err := s.resources.EventsForRef(ctx, rec.ClusterID, ref, resolvedUID, p.WarningsOnly)
	if err != nil {
		return failErr(err)
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}
	if resp := s.verifySubjectUID(ctx, rec, ref, p.ExpectedUID); !resp.OK {
		return resp
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}

	scope := s.projectionScope(rec)
	items := make([]export.ExportEvent, 0, min(len(rows), limit))
	for _, row := range rows {
		ev, ok := export.EventFromRow(row, scope, "core/v1/events")
		if !ok {
			continue
		}
		items = append(items, ev)
		if len(items) >= limit {
			break
		}
	}
	coverage := "complete"
	if len(items) < len(rows) {
		coverage = "partial"
	}
	payload := export.EventsResult{
		SchemaVersion: domain.McpSchemaVersion,
		ClusterID:     rec.ClusterID,
		Subject: export.SubjectRef{
			Kind:      string(ref.Kind),
			Namespace: ref.Namespace,
			Name:      ref.Name,
			UID:       resolvedUID,
		},
		Items: items,
		Coverage: export.CoverageEnvelope{
			State: coverage,
			Limits: &export.CoverageLimitsNote{
				MaxItems:       pageSize,
				MaxResultBytes: maxResultBytes,
			},
		},
		ObservedAt:         time.Now().UTC(),
		EventCollection:    "currently_retained",
		HistoricalCoverage: "unknown",
		RetentionKnown:     false,
		SubjectIdentity:    subjectIdentity(resolvedUID, p.ExpectedUID),
	}
	return success(payload)
}

func subjectIdentity(resolved, expected string) string {
	switch {
	case resolved == "":
		return "unresolved"
	case expected != "" && expected == resolved:
		return "uid_verified"
	default:
		return "resolved"
	}
}

func (s *Service) getResourceMetrics(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	if err := authz.AuthorizeMetrics(rec); err != nil {
		return fail(contract.ErrForbiddenScope, err.Error())
	}
	var p metricsParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fail(contract.ErrInvalidInput, "invalid params")
	}
	if p.ClusterID != rec.ClusterID {
		return fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	id, resp := s.resolveIdentity(rec, p.Kind)
	if !resp.OK {
		return resp
	}
	if id.Kind != domain.KindPod {
		return fail(contract.ErrInvalidInput, `kind must be "pods" in OI-03`)
	}
	if err := authz.AuthorizeKind(rec, domain.KindPod); err != nil {
		return fail(contract.ErrForbiddenScope, err.Error())
	}
	if p.Namespace == "" {
		return fail(contract.ErrInvalidInput, "namespace required")
	}
	if !rec.NamespaceAllowed(p.Namespace) {
		return fail(contract.ErrForbiddenScope, "namespace not granted")
	}

	filter := func(ns, name string) bool {
		return rec.NamespaceAllowed(ns)
	}
	samples, state, err := s.resources.PodMetricsForNamespace(ctx, rec.ClusterID, p.Namespace, p.Name, filter)
	if err != nil {
		return failErr(err)
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}

	cacheAge := s.resources.UsageCacheAgeSec(rec.ClusterID)
	items := make([]export.MetricSample, 0, len(samples))
	for _, sm := range samples {
		sampleState := "observed"
		if sm.Pending {
			sampleState = "pending"
		}
		if sm.CPUUsed == nil && sm.MemUsed == nil && !sm.Pending {
			sampleState = "unavailable"
		}
		m := export.MetricSample{
			Name:               sm.Name,
			Namespace:          sm.Namespace,
			UID:                export.CleanObjectName(sm.UID),
			SampleState:        sampleState,
			CPUUsedMilli:       sm.CPUUsed,
			MemoryUsedBytes:    sm.MemUsed,
			CPURequestMilli:    sm.CPURequest,
			MemoryRequestBytes: sm.MemRequest,
			CPULimitMilli:      sm.CPULimit,
			MemoryLimitBytes:   sm.MemLimit,
		}
		if !sm.SampledAt.IsZero() {
			ts := sm.SampledAt.UTC()
			m.SampledAt = &ts
		}
		if sm.WindowSec > 0 {
			w := sm.WindowSec
			m.WindowSec = &w
		}
		for _, c := range sm.Containers {
			m.Containers = append(m.Containers, export.ContainerMetricSample{
				Name:            c.Name,
				CPUUsedMilli:    c.CPUUsed,
				MemoryUsedBytes: c.MemUsed,
				SampleState:     sampleState,
			})
		}
		items = append(items, m)
	}
	if state == "" {
		state = "unavailable"
	}
	payload := export.MetricsResult{
		SchemaVersion: domain.McpSchemaVersion,
		ClusterID:     rec.ClusterID,
		Kind:          string(domain.KindPod),
		Namespace:     p.Namespace,
		MetricsState:  state,
		Items:         items,
		Source:        "metrics.k8s.io",
		CacheAgeSec:   cacheAge,
		Coverage: export.CoverageEnvelope{
			State: coverageForMetrics(state, p.Name, items),
		},
		ObservedAt: time.Now().UTC(),
	}
	return success(payload)
}

func coverageForMetrics(state, name string, items []export.MetricSample) string {
	if state == "unavailable" {
		return "unknown"
	}
	if name != "" && len(items) == 0 {
		return "partial"
	}
	return "complete"
}

func (s *Service) relatedScope(rec *grant.Record) resources.RelatedScope {
	return resources.RelatedScope{
		AllowKind: func(kind domain.Kind) bool {
			return authz.AuthorizeKind(rec, kind) == nil
		},
		AllNamespaces: rec.AllNamespaces,
		Usage:         false,
	}
}

func relatedWithheldForRef(rec *grant.Record, kind domain.Kind) []export.CoverageWithheld {
	var out []export.CoverageWithheld
	missing := func(k domain.Kind) {
		if authz.AuthorizeKind(rec, k) != nil {
			out = append(out, export.CoverageWithheld{Scope: string(k), Code: contract.ErrWithheldByGrant})
		}
	}
	switch kind {
	case domain.KindDeployment:
		missing(domain.KindReplicaSet)
		missing(domain.KindPod)
	case domain.KindStatefulSet, domain.KindDaemonSet, domain.KindReplicaSet, domain.KindJob:
		missing(domain.KindPod)
	case domain.KindCronJob:
		missing(domain.KindJob)
	case domain.KindService:
		missing(domain.KindPod)
	case domain.KindNode:
		missing(domain.KindPod)
	}
	return out
}

func dedupeWithheld(in []export.CoverageWithheld) []export.CoverageWithheld {
	seen := map[string]struct{}{}
	var out []export.CoverageWithheld
	for _, w := range in {
		key := w.Scope + "\x00" + w.Code
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scope == out[j].Scope {
			return out[i].Code < out[j].Code
		}
		return out[i].Scope < out[j].Scope
	})
	return out
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
