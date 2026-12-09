package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/incident"
	"biebie-kube/internal/mcp/authz"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/permissions"
	"biebie-kube/internal/resources"
)

const dummyCursorToken = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFG" // 43-byte base64url SHA-256 width

func effectivePageLimit(raw int) (int, error) {
	if raw < 0 {
		return 0, fmt.Errorf("invalid limit")
	}
	if raw == 0 {
		return defaultPageSize, nil
	}
	if raw > pageSize {
		return pageSize, nil
	}
	return raw, nil
}

func (s *Service) kindLookup(clusterID string) authz.KindLookup {
	if s.clusters == nil {
		return nil
	}
	return func(kind domain.Kind) (domain.KindInfo, bool) {
		return s.clusters.LookupKind(clusterID, kind)
	}
}

// projectionScope builds an authorization-aware reference filter from the grant
// and session catalogue without issuing any Kubernetes API calls.
func (s *Service) projectionScope(rec *grant.Record) export.ProjectionScope {
	lookup := s.kindLookup(rec.ClusterID)
	implemented := permissions.ImplementedSet()

	allowIdentity := func(id authz.ResourceIdentity, namespace string) bool {
		if authz.AuthorizeKind(rec, id.Kind) != nil {
			return false
		}
		if authz.VerifyServedIdentity(id, lookup) != nil {
			return false
		}
		if authz.IsClusterScopedInventoryKind(id.Kind) {
			return rec.ClusterScopedReads()
		}
		return namespace != "" && rec.NamespaceAllowed(namespace)
	}

	return export.ProjectionScope{
		AllowKind: func(kind domain.Kind, namespace string) bool {
			permID, ok := authz.PermissionForKind(kind)
			if !ok {
				return false
			}
			def, ok := implemented[permID]
			if !ok || def.EvidenceOnly {
				return false
			}
			catInfo, ok := domain.Lookup(kind)
			if !ok {
				return false
			}
			id := authz.ResourceIdentity{
				Permission: permID,
				Kind:       kind,
				APIGroup:   def.APIGroup,
				Version:    catInfo.Version,
				Resource:   def.Resource,
				Namespaced: catInfo.Namespaced,
			}
			return allowIdentity(id, namespace)
		},
		ResolveControllerRef: func(apiVersion, kindName, namespace string) (export.ResolvedRef, bool) {
			id, err := authz.ResolveCrossVersionRef(apiVersion, kindName)
			if err != nil || !allowIdentity(id, namespace) {
				return export.ResolvedRef{}, false
			}
			return export.ResolvedRef{Kind: id.Kind, APIGroup: id.APIGroup}, true
		},
		ResolveObjectRef: func(apiVersion, kindName, namespace string) (export.ResolvedRef, bool) {
			id, err := authz.ResolveObjectRef(apiVersion, kindName)
			if err != nil || !allowIdentity(id, namespace) {
				return export.ResolvedRef{}, false
			}
			return export.ResolvedRef{Kind: id.Kind, APIGroup: id.APIGroup}, true
		},
	}
}

func (s *Service) cursorBinding(rec *grant.Record, id authz.ResourceIdentity, nsScope string, limit int) grant.CursorBinding {
	return grant.CursorBinding{
		GrantID:        rec.ID,
		ClusterID:      rec.ClusterID,
		SessionEpoch:   rec.SessionEpoch,
		APIGroup:       id.APIGroup,
		Resource:       id.Resource,
		NamespaceScope: nsScope,
		Query:          "limit=" + strconv.Itoa(limit),
	}
}

func (s *Service) resolveCursor(rec *grant.Record, binding grant.CursorBinding, cursor string) (grant.CursorState, error) {
	if cursor == "" {
		return grant.CursorState{}, nil
	}
	if rec.Cursors == nil {
		return grant.CursorState{}, fmt.Errorf("invalid cursor")
	}
	return rec.Cursors.ResolvePage(binding, cursor)
}

func (s *Service) serveBufferedOverflow(
	rec *grant.Record,
	binding grant.CursorBinding,
	state grant.CursorState,
	limit int,
) (Response, bool) {
	if len(state.Overflow) == 0 {
		return Response{}, false
	}
	take := len(state.Overflow)
	if take > limit {
		take = limit
	}
	items := make([]export.ResourceSummary, 0, take)
	for i := 0; i < take; i++ {
		var item export.ResourceSummary
		if err := json.Unmarshal(state.Overflow[i], &item); err != nil {
			return fail(contract.ErrInvalidInput, "invalid cursor"), true
		}
		items = append(items, item)
	}
	nextState := grant.CursorState{
		KubeContinue: state.KubeContinue,
		NextIndex:    state.NextIndex,
		HasNextIndex: state.HasNextIndex,
	}
	if take < len(state.Overflow) {
		nextState.Overflow = state.Overflow[take:]
	}
	return s.encodeListPage(rec, binding, items, nextState, "complete"), true
}

func (s *Service) encodeListPage(
	rec *grant.Record,
	binding grant.CursorBinding,
	items []export.ResourceSummary,
	nextState grant.CursorState,
	coverage string,
) Response {
	if items == nil {
		items = []export.ResourceSummary{}
	}
	hasMore := nextState.KubeContinue != "" || nextState.HasNextIndex || len(nextState.Overflow) > 0

	// Fast path: check if the full page fits within maxResultBytes.
	probeCursor := ""
	if hasMore {
		probeCursor = dummyCursorToken
	}
	candidate := export.ListResourcesResult{
		SchemaVersion:      domain.McpSchemaVersion,
		Items:              items,
		NextCursor:         probeCursor,
		Truncated:          hasMore,
		Coverage:           coverage,
		CollectionComplete: !hasMore,
	}
	raw, err := json.Marshal(candidate)
	if err != nil {
		return fail(contract.ErrInvalidInput, "could not encode result")
	}
	if len(raw) <= maxResultBytes {
		if hasMore {
			if rec.Cursors == nil {
				return fail(contract.ErrInvalidInput, "cursor store unavailable")
			}
			candidate.NextCursor = rec.Cursors.IssuePage(binding, nextState)
		}
		return success(candidate)
	}

	if len(items) <= 1 {
		return fail(contract.ErrResultTooLarge, "result too large")
	}
	if rec.Cursors == nil {
		return fail(contract.ErrResultTooLarge, "result too large")
	}

	// Lossless truncation: find the largest prefix that fits within 64 KiB and
	// buffer the remaining authorized summaries into the grant-bound cursor so
	// zero authorized items are ever skipped across pages.
	rawItems := make([]json.RawMessage, len(items))
	for i := range items {
		b, mErr := json.Marshal(items[i])
		if mErr != nil {
			return fail(contract.ErrInvalidInput, "could not encode result")
		}
		rawItems[i] = b
	}

	low, high, best := 1, len(items)-1, 0
	for low <= high {
		mid := (low + high) / 2
		probe := export.ListResourcesResult{
			SchemaVersion:      domain.McpSchemaVersion,
			Items:              items[:mid],
			NextCursor:         dummyCursorToken,
			Truncated:          true,
			Coverage:           coverage,
			CollectionComplete: false,
		}
		b, mErr := json.Marshal(probe)
		if mErr == nil && len(b) <= maxResultBytes {
			best = mid
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	if best == 0 {
		return fail(contract.ErrResultTooLarge, "result too large")
	}

	combinedOverflow := make([]json.RawMessage, 0, len(rawItems[best:])+len(nextState.Overflow))
	combinedOverflow = append(combinedOverflow, rawItems[best:]...)
	combinedOverflow = append(combinedOverflow, nextState.Overflow...)

	truncState := grant.CursorState{
		KubeContinue: nextState.KubeContinue,
		NextIndex:    nextState.NextIndex,
		HasNextIndex: nextState.HasNextIndex,
		Overflow:     combinedOverflow,
	}
	final := export.ListResourcesResult{
		SchemaVersion:      domain.McpSchemaVersion,
		Items:              items[:best],
		NextCursor:         rec.Cursors.IssuePage(binding, truncState),
		Truncated:          true,
		Coverage:           coverage,
		CollectionComplete: false,
	}
	return success(final)
}

// listNamespaces enforces explicit namespace isolation:
//   - All-namespaces grants (rec.AllNamespaces == true) with PermNamespaces may
//     page through cluster Namespaces via PageList (or inspect a single namespace
//     when p.Namespace != "").
//   - Explicit-namespace grants (rec.AllNamespaces == false) NEVER call cluster-wide
//     LIST on namespaces, even when cluster_scoped_inventory is enabled; they issue
//     bounded individual GETs only for authorized namespace names.
func (s *Service) listNamespaces(
	ctx context.Context,
	rec *grant.Record,
	id authz.ResourceIdentity,
	p listParams,
	limit int,
) Response {
	if p.Namespace != "" && !rec.NamespaceAllowed(p.Namespace) {
		return fail(contract.ErrForbiddenScope, "namespace not granted")
	}

	projScope := s.projectionScope(rec)
	info, _ := s.clusters.LookupKind(rec.ClusterID, domain.KindNamespace)

	if p.Namespace == "" && rec.AllNamespaces {
		binding := s.cursorBinding(rec, id, "all", limit)
		state, err := s.resolveCursor(rec, binding, p.Cursor)
		if err != nil {
			return fail(contract.ErrInvalidInput, "invalid cursor")
		}
		if resp, ok := s.serveBufferedOverflow(rec, binding, state, limit); ok {
			return resp
		}
		objs, nextContinue, err := s.resources.PageList(ctx, rec.ClusterID, domain.KindNamespace, resources.PageListOptions{
			Limit:    int64(limit),
			Continue: state.KubeContinue,
		})
		if err != nil {
			return failErr(err)
		}
		if ctx.Err() != nil {
			return failErr(ctx.Err())
		}
		if !s.grantStillValid(rec) {
			return failErr(incident.ErrGrantNoLongerValid)
		}
		items := make([]export.ResourceSummary, 0, len(objs))
		for _, obj := range objs {
			items = append(items, export.SummaryFromObjectScoped(info, obj, projScope))
		}
		return s.encodeListPage(rec, binding, items, grant.CursorState{KubeContinue: nextContinue}, "complete")
	}

	var targets []string
	var nsScope string
	if p.Namespace != "" {
		targets = []string{p.Namespace}
		nsScope = "ns:" + p.Namespace
	} else {
		targets = sortedKeys(rec.Namespaces)
		nsScope = "explicit:" + strings.Join(targets, ",")
	}

	binding := s.cursorBinding(rec, id, nsScope, limit)
	state, err := s.resolveCursor(rec, binding, p.Cursor)
	if err != nil || state.NextIndex < 0 || state.NextIndex > len(targets) {
		return fail(contract.ErrInvalidInput, "invalid cursor")
	}
	if resp, ok := s.serveBufferedOverflow(rec, binding, state, limit); ok {
		return resp
	}

	items := make([]export.ResourceSummary, 0, min(limit, len(targets)-state.NextIndex))
	var hadErr error
	idx := state.NextIndex
	for idx < len(targets) && len(items) < limit {
		if ctx.Err() != nil {
			return failErr(ctx.Err())
		}
		if !s.grantStillValid(rec) {
			return failErr(incident.ErrGrantNoLongerValid)
		}
		nsName := targets[idx]
		idx++
		obj, getErr := s.resources.Get(ctx, rec.ClusterID, domain.ResourceRef{
			Kind: domain.KindNamespace,
			Name: nsName,
		})
		if getErr != nil {
			if apierrors.IsNotFound(getErr) {
				continue
			}
			hadErr = getErr
			continue
		}
		items = append(items, export.SummaryFromObjectScoped(info, obj, projScope))
	}

	if len(items) == 0 && hadErr != nil {
		return failErr(hadErr)
	}
	coverage := "complete"
	if hadErr != nil {
		coverage = "partial"
	}
	nextState := grant.CursorState{}
	if idx < len(targets) {
		nextState = grant.CursorState{NextIndex: idx, HasNextIndex: true}
	}
	return s.encodeListPage(rec, binding, items, nextState, coverage)
}
