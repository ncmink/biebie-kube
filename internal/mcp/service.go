package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"biebie-kube/internal/cluster"
	"biebie-kube/internal/domain"
	"biebie-kube/internal/incident"
	"biebie-kube/internal/mcp/authz"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/resources"

	bctx "github.com/ncmink/biebie-protocol/context"
)

// Service dispatches MCP tool calls inside the desktop process.
type Service struct {
	enabled   bool
	grants    *grant.Store
	limits    *grant.Limits
	audit     *grant.Audit
	clusters  *cluster.Manager
	repo      *cluster.Repository
	resources *resources.Service
	incident  *incident.Service
}

// NewService wires MCP dispatch. Grants may be nil until Enable.
func NewService(
	clusters *cluster.Manager,
	repo *cluster.Repository,
	resources *resources.Service,
	incident *incident.Service,
	grants *grant.Store,
) *Service {
	return &Service{
		clusters:  clusters,
		repo:      repo,
		resources: resources,
		incident:  incident,
		grants:    grants,
		limits:    grant.NewLimits(),
		audit:     grant.NewAudit(),
	}
}

// Enabled reports whether MCP grants are accepted.
func (s *Service) Enabled() bool { return s.enabled && s.grants != nil }

// SetEnabled toggles grant creation.
func (s *Service) SetEnabled(on bool) { s.enabled = on }

// Grants exposes the store for lifecycle hooks.
func (s *Service) Grants() *grant.Store { return s.grants }

// CreateGrant issues a grant when MCP is enabled.
func (s *Service) CreateGrant(in domain.McpGrantInput) (domain.McpGrant, error) {
	if !s.Enabled() {
		return domain.McpGrant{}, fmt.Errorf("MCP is disabled")
	}
	epoch := s.clusters.SessionEpoch(in.ClusterID)
	if epoch == "" {
		return domain.McpGrant{}, fmt.Errorf("cluster is not connected")
	}
	if cluster, err := s.repo.Get(in.ClusterID); err == nil {
		if cluster.EnvironmentKind == bctx.EnvironmentProduction && !in.ProductionAck {
			return domain.McpGrant{}, fmt.Errorf("production cluster requires extra confirmation")
		}
	}
	view, _, err := s.grants.Create(in, epoch)
	if err != nil {
		return domain.McpGrant{}, err
	}
	if cluster, err := s.repo.Get(in.ClusterID); err == nil {
		view.ClusterName = cluster.Name
		view.Environment = string(cluster.EnvironmentKind)
	}
	return view, nil
}

// ListGrants returns active grants.
func (s *Service) ListGrants() []domain.McpGrant {
	if s.grants == nil {
		return nil
	}
	out := s.grants.List()
	for i := range out {
		if c, err := s.repo.Get(out[i].ClusterID); err == nil {
			out[i].ClusterName = c.Name
			out[i].Environment = string(c.EnvironmentKind)
		}
	}
	return out
}

// RevokeGrant removes a grant.
func (s *Service) RevokeGrant(id string) bool {
	if s.grants == nil {
		return false
	}
	return s.grants.Revoke(id)
}

// RevokeAll grants.
func (s *Service) RevokeAll() int {
	if s.grants == nil {
		return 0
	}
	return s.grants.RevokeAll()
}

// Activity returns recent MCP audit metadata.
func (s *Service) Activity() []domain.McpActivityEntry {
	if s.audit == nil {
		return nil
	}
	rows := s.audit.Snapshot()
	out := make([]domain.McpActivityEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, domain.McpActivityEntry{
			At:           r.At,
			GrantID:      r.GrantID,
			ClientLabel:  r.ClientLabel,
			Tool:         r.Tool,
			ClusterID:    r.ClusterID,
			Namespace:    r.Namespace,
			Kind:         r.Kind,
			Outcome:      r.Outcome,
			DurationMs:   r.DurationMs,
			DenialReason: r.DenialReason,
		})
	}
	return out
}

// Request is one IPC call from the helper.
type Request struct {
	Token  string          `json:"token"`
	Tool   domain.McpTool  `json:"tool"`
	Params json.RawMessage `json:"params"`
}

// Response is the IPC reply.
type Response struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Code  string          `json:"code,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// Handle serves one authenticated tool call.
func (s *Service) Handle(ctx context.Context, token []byte, req Request) Response {
	started := time.Now()
	if s.grants == nil {
		return fail(contract.ErrDesktopUnavailable, "desktop is not ready")
	}
	rec, err := s.grants.Authorize(token)
	if err != nil {
		return fail(contract.ErrGrantNotFound, "grant is missing or expired")
	}
	var resp Response
	var auditNS, auditKind string
	defer func() {
		if s.audit == nil || rec == nil {
			return
		}
		outcome := "ok"
		denial := ""
		if !resp.OK {
			if resp.Code != "" {
				outcome = resp.Code
			} else {
				outcome = "error"
			}
			denial = resp.Error
		}
		s.audit.RecordEvent(grant.AuditEntry{
			At:           time.Now().UTC(),
			GrantID:      rec.ID,
			ClientLabel:  rec.ClientLabel,
			Tool:         req.Tool,
			ClusterID:    rec.ClusterID,
			Namespace:    auditNS,
			Kind:         auditKind,
			Outcome:      outcome,
			DurationMs:   time.Since(started).Milliseconds(),
			DenialReason: denial,
		})
	}()
	if s.clusters.SessionEpoch(rec.ClusterID) != rec.SessionEpoch {
		s.grants.Revoke(rec.ID)
		resp = fail(contract.ErrStaleEpoch, "cluster session changed")
		return resp
	}
	if !rec.AllowsTool(req.Tool) {
		resp = fail(contract.ErrForbiddenScope, "tool not granted")
		return resp
	}
	deadline := time.Now().Add(5 * time.Second)
	if !s.limits.Acquire(rec.ID, deadline) {
		resp = fail(contract.ErrBusy, "too many concurrent MCP requests")
		return resp
	}
	defer s.limits.Release(rec.ID)

	switch req.Tool {
	case domain.McpToolListSharedClusters:
		resp = s.listSharedClusters(rec)
	case domain.McpToolListResources:
		auditNS, auditKind = auditFieldsFromList(req.Params)
		resp = s.listResources(ctx, rec, req.Params)
	case domain.McpToolGetResourceSummary:
		auditNS, auditKind = auditFieldsFromRef(req.Params)
		resp = s.getSummary(ctx, rec, req.Params)
	case domain.McpToolExplainResource:
		auditNS, auditKind = auditFieldsFromRef(req.Params)
		resp = s.explain(ctx, rec, req.Params)
	default:
		resp = fail(contract.ErrUnknownTool, "unknown tool")
	}
	if resp.OK && s.clusters.SessionEpoch(rec.ClusterID) != rec.SessionEpoch {
		s.grants.Revoke(rec.ID)
		resp = fail(contract.ErrStaleEpoch, "cluster session changed")
	}
	return resp
}

func fail(code, msg string) Response {
	return Response{OK: false, Code: code, Error: msg}
}

func success(data any) Response {
	raw, err := json.Marshal(data)
	if err != nil {
		return fail(contract.ErrInvalidInput, "could not encode result")
	}
	if len(raw) > 64*1024 {
		return fail(contract.ErrResultTooLarge, "result too large")
	}
	return Response{OK: true, Data: raw}
}

func (s *Service) listSharedClusters(rec *grant.Record) Response {
	view, ok := s.grants.Get(rec.ID)
	if !ok {
		return fail(contract.ErrGrantNotFound, "grant not found")
	}
	if c, err := s.repo.Get(rec.ClusterID); err == nil {
		view.ClusterName = c.Name
		view.Environment = string(c.EnvironmentKind)
	}
	type item struct {
		ClusterID   string   `json:"clusterId"`
		ClusterName string   `json:"clusterName"`
		Environment string   `json:"environment,omitempty"`
		State       string   `json:"state"`
		Namespaces  []string `json:"namespaces"`
		Tools       []string `json:"tools"`
	}
	session := s.clusters.Session(rec.ClusterID)
	tools := make([]string, 0, len(view.Tools))
	for _, t := range view.Tools {
		tools = append(tools, string(t))
	}
	return success(map[string]any{
		"schemaVersion": domain.McpSchemaVersion,
		"clusters": []item{{
			ClusterID:   view.ClusterID,
			ClusterName: view.ClusterName,
			Environment: view.Environment,
			State:       string(session.State),
			Namespaces:  view.Namespaces,
			Tools:       tools,
		}},
	})
}

type listParams struct {
	ClusterID string `json:"clusterId"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Cursor    string `json:"cursor,omitempty"`
}

func (s *Service) listResources(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	var p listParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fail(contract.ErrInvalidInput, "invalid params")
	}
	if p.ClusterID != rec.ClusterID {
		return fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	if !rec.NamespaceAllowed(p.Namespace) {
		return fail(contract.ErrForbiddenScope, "namespace not granted")
	}
	kind := domain.Kind(p.Kind)
	if err := authz.AuthorizeKind(rec, kind); err != nil {
		return fail(contract.ErrForbiddenScope, err.Error())
	}
	kubeContinue := p.Cursor
	if rec.Cursors != nil && p.Cursor != "" {
		resolved, err := rec.Cursors.Resolve(rec.ID, p.Kind, p.Namespace, p.Cursor)
		if err != nil {
			return fail(contract.ErrInvalidInput, "invalid cursor")
		}
		kubeContinue = resolved
	}
	objs, cursor, err := s.resources.PageList(ctx, rec.ClusterID, kind, resources.PageListOptions{
		Namespace: p.Namespace,
		Limit:     100,
		Continue:  kubeContinue,
	})
	if err != nil {
		return fail(contract.ErrPartial, err.Error())
	}
	info, _ := s.clusters.LookupKind(rec.ClusterID, kind)
	items := make([]export.ResourceSummary, 0, len(objs))
	for _, obj := range objs {
		items = append(items, export.SummaryFromObject(info, obj))
	}
	nextCursor := cursor
	if rec.Cursors != nil {
		nextCursor = rec.Cursors.Issue(rec.ID, p.Kind, p.Namespace, cursor)
	}
	return success(export.ListResourcesResult{
		SchemaVersion: domain.McpSchemaVersion,
		Items:         items,
		NextCursor:    nextCursor,
		Truncated:     cursor != "",
		Coverage:      "complete",
	})
}

type refParams struct {
	ClusterID   string `json:"clusterId"`
	Kind        string `json:"kind"`
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	ExpectedUID string `json:"expectedUid,omitempty"`
}

func (s *Service) getSummary(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	ref, resp := s.parseRef(rec, raw)
	if !resp.OK {
		return resp
	}
	obj, err := s.resources.Get(ctx, rec.ClusterID, ref)
	if err != nil {
		return fail(contract.ErrPartial, err.Error())
	}
	if p := mustUnmarshalRef(raw); p.ExpectedUID != "" && string(obj.GetUID()) != p.ExpectedUID {
		return fail(contract.ErrStaleEpoch, "object uid changed")
	}
	info, _ := s.clusters.LookupKind(rec.ClusterID, ref.Kind)
	return success(export.SummaryFromObject(info, obj))
}

func (s *Service) explain(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	ref, resp := s.parseRef(rec, raw)
	if !resp.OK {
		return resp
	}
	if err := authz.AuthorizeExplain(rec, ref.Kind); err != nil {
		return fail(contract.ErrWithheldByGrant, err.Error())
	}
	scope := incident.Scope{NamespaceScoped: !rec.ClusterScopedReads()}
	report, err := s.incident.ExplainScoped(ctx, rec.ClusterID, ref, scope)
	if err != nil {
		return fail(contract.ErrPartial, err.Error())
	}
	return success(export.ExplainFromReport(report))
}

func (s *Service) parseRef(rec *grant.Record, raw json.RawMessage) (domain.ResourceRef, Response) {
	var p refParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.ResourceRef{}, fail(contract.ErrInvalidInput, "invalid params")
	}
	if p.ClusterID != rec.ClusterID {
		return domain.ResourceRef{}, fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	if p.Namespace != "" && !rec.NamespaceAllowed(p.Namespace) {
		return domain.ResourceRef{}, fail(contract.ErrForbiddenScope, "namespace not granted")
	}
	kind := domain.Kind(p.Kind)
	if err := authz.AuthorizeKind(rec, kind); err != nil {
		return domain.ResourceRef{}, fail(contract.ErrForbiddenScope, err.Error())
	}
	return domain.ResourceRef{Kind: kind, Namespace: p.Namespace, Name: p.Name}, Response{OK: true}
}

func auditFieldsFromList(raw json.RawMessage) (ns, kind string) {
	var p listParams
	_ = json.Unmarshal(raw, &p)
	return p.Namespace, p.Kind
}

func auditFieldsFromRef(raw json.RawMessage) (ns, kind string) {
	var p refParams
	_ = json.Unmarshal(raw, &p)
	return p.Namespace, p.Kind
}

func mustUnmarshalRef(raw json.RawMessage) refParams {
	var p refParams
	_ = json.Unmarshal(raw, &p)
	return p
}