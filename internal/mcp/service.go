package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"biebie-kube/internal/cluster"
	"biebie-kube/internal/domain"
	"biebie-kube/internal/incident"
	"biebie-kube/internal/mcp/authz"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/httptransport"
	"biebie-kube/internal/mcp/remote"
	"biebie-kube/internal/resources"

	bctx "github.com/ncmink/biebie-protocol/context"
)

// Service dispatches MCP tool calls inside the desktop process.
type Service struct {
	enabled        bool
	grants         *grant.Store
	remote         *remote.Store
	remoteSettings domain.McpRemoteSettings
	httpSrv        *httptransport.Server
	remoteMu       sync.Mutex
	limits         *grant.Limits
	audit          *grant.Audit
	clusters       *cluster.Manager
	repo           *cluster.Repository
	resources      *resources.Service
	incident       *incident.Service
}

// NewService wires MCP dispatch. Grants may be nil until Enable.
func NewService(
	clusters *cluster.Manager,
	repo *cluster.Repository,
	resources *resources.Service,
	incident *incident.Service,
	grants *grant.Store,
	remotePub *remote.Store,
) *Service {
	return &Service{
		clusters:  clusters,
		repo:      repo,
		resources: resources,
		incident:  incident,
		grants:    grants,
		remote:    remotePub,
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
	ok := s.grants.Revoke(id)
	if ok && s.remote != nil {
		s.remote.RevokeForGrant(id)
	}
	return ok
}

// RevokeAll grants.
func (s *Service) RevokeAll() int {
	if s.grants == nil {
		return 0
	}
	n := s.grants.RevokeAll()
	if s.remote != nil {
		s.remote.RevokeAll()
	}
	return n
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
			At:            r.At,
			GrantID:       r.GrantID,
			PublicationID: r.PublicationID,
			Transport:     r.Transport,
			ClientLabel:   r.ClientLabel,
			Tool:          r.Tool,
			ClusterID:     r.ClusterID,
			Namespace:     r.Namespace,
			Kind:          r.Kind,
			Outcome:       r.Outcome,
			DurationMs:    r.DurationMs,
			DenialReason:  r.DenialReason,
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
type Response = contract.Response

// Serve adapts Handle to the bridge's handler interface.
func (s *Service) Serve(ctx context.Context, token []byte, tool domain.McpTool, params json.RawMessage) Response {
	if s.remote != nil && s.remote.MatchesBearer(token) {
		return fail(contract.ErrUnauthorized, "credential not valid for local transport")
	}
	return s.Handle(ctx, token, Request{Tool: tool, Params: params})
}

// Handle serves one authenticated tool call.
func (s *Service) Handle(ctx context.Context, token []byte, req Request) Response {
	if s.grants == nil {
		return fail(contract.ErrDesktopUnavailable, "desktop is not ready")
	}
	rec, err := s.grants.Authorize(token)
	if err != nil {
		return fail(contract.ErrGrantNotFound, "grant is missing or expired")
	}
	return s.dispatch(ctx, rec, req, "bridge", "")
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
