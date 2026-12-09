package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"biebie-kube/internal/argocd"
	"biebie-kube/internal/certhealth"
	"biebie-kube/internal/cluster"
	"biebie-kube/internal/domain"
	"biebie-kube/internal/gitops"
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
	enabled        atomic.Bool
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
	certhealth     *certhealth.Service
	argocd         *argocd.Service
	gitops         *gitops.Service
	build          BuildMetadata
}

// SetBuildMetadata records the version, revision and modified state stamped
// into the desktop binary. Call before serving requests.
func (s *Service) SetBuildMetadata(m BuildMetadata) { s.build = m }

// NewService wires MCP dispatch. Grants may be nil until Enable.
func NewService(
	clusters *cluster.Manager,
	repo *cluster.Repository,
	resources *resources.Service,
	incident *incident.Service,
	certs *certhealth.Service,
	argo *argocd.Service,
	gi *gitops.Service,
	grants *grant.Store,
	remotePub *remote.Store,
) *Service {
	return &Service{
		clusters:   clusters,
		repo:       repo,
		resources:  resources,
		incident:   incident,
		certhealth: certs,
		argocd:     argo,
		gitops:     gi,
		grants:     grants,
		remote:     remotePub,
		limits:     grant.NewLimits(),
		audit:      grant.NewAudit(),
	}
}

// Enabled reports whether MCP grants and new credentials are accepted.
func (s *Service) Enabled() bool { return s.enabled.Load() && s.grants != nil }

// SetEnabled toggles new grant and credential issuance.
func (s *Service) SetEnabled(on bool) { s.enabled.Store(on) }

// Grants exposes the store for lifecycle hooks.
func (s *Service) Grants() *grant.Store { return s.grants }

func (s *Service) validateActiveGrantTarget(clusterID string, productionAck bool) (string, error) {
	if !s.Enabled() {
		return "", fmt.Errorf("MCP is disabled")
	}
	if s.clusters == nil {
		return "", fmt.Errorf("cluster manager is unavailable")
	}
	epoch := s.clusters.SessionEpoch(clusterID)
	if epoch == "" {
		return "", fmt.Errorf("cluster is not connected")
	}
	if s.repo != nil {
		if cluster, err := s.repo.Get(clusterID); err == nil {
			if cluster.EnvironmentKind == bctx.EnvironmentProduction && !productionAck {
				return "", fmt.Errorf("production cluster requires extra confirmation")
			}
		}
	}
	return epoch, nil
}

// CreateGrant issues a grant when MCP is enabled.
func (s *Service) CreateGrant(in domain.McpGrantInput) (domain.McpGrant, error) {
	epoch, err := s.validateActiveGrantTarget(in.ClusterID, in.ProductionAck)
	if err != nil {
		return domain.McpGrant{}, err
	}
	view, _, err := s.grants.Create(in, epoch)
	if err != nil {
		return domain.McpGrant{}, err
	}
	s.enrichGrantView(&view)
	return view, nil
}

// IssueLocalCredential explicitly issues a local stdio bridge credential for an
// existing active grant (for example converting Remote-only → Dual access).
func (s *Service) IssueLocalCredential(grantID string) (domain.McpGrant, error) {
	if !s.Enabled() {
		return domain.McpGrant{}, fmt.Errorf("MCP is disabled")
	}
	rec, ok := s.grants.RecordByID(grantID)
	if !ok {
		return domain.McpGrant{}, fmt.Errorf("grant not found")
	}
	if s.clusters != nil && s.clusters.SessionEpoch(rec.ClusterID) != rec.SessionEpoch {
		s.RevokeGrant(grantID)
		return domain.McpGrant{}, fmt.Errorf("cluster session changed")
	}
	if s.repo != nil {
		if cluster, err := s.repo.Get(rec.ClusterID); err == nil {
			if cluster.EnvironmentKind == bctx.EnvironmentProduction && !rec.ProductionAck {
				return domain.McpGrant{}, fmt.Errorf("production cluster requires extra confirmation")
			}
		}
	}
	view, _, err := s.grants.IssueLocalCredential(grantID)
	if err != nil {
		return domain.McpGrant{}, err
	}
	s.enrichGrantView(&view)
	return view, nil
}

// RevokeLocalCredential revokes only the local stdio bridge credential for grantID,
// leaving the underlying authorization grant and any remote HTTP bearers active.
func (s *Service) RevokeLocalCredential(grantID string) bool {
	if s.grants == nil {
		return false
	}
	return s.grants.RevokeLocalCredential(grantID)
}

func (s *Service) enrichGrantView(view *domain.McpGrant) {
	if s.repo == nil || view == nil {
		return
	}
	if c, err := s.repo.Get(view.ClusterID); err == nil {
		view.ClusterName = c.Name
		view.Environment = string(c.EnvironmentKind)
	}
}

// ListGrants returns active grants.
func (s *Service) ListGrants() []domain.McpGrant {
	if s.grants == nil {
		return nil
	}
	out := s.grants.List()
	for i := range out {
		s.enrichGrantView(&out[i])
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
	if len(raw) > maxResultBytes {
		return fail(contract.ErrResultTooLarge, "result too large")
	}
	return Response{OK: true, Data: raw}
}

func (s *Service) listSharedClusters(rec *grant.Record) Response {
	view, ok := s.grants.Get(rec.ID)
	if !ok {
		return fail(contract.ErrGrantNotFound, "grant not found")
	}
	s.enrichGrantView(&view)
	type item struct {
		ClusterID      string               `json:"clusterId"`
		ClusterName    string               `json:"clusterName"`
		Environment    string               `json:"environment,omitempty"`
		State          string               `json:"state"`
		Namespaces     []string             `json:"namespaces"`
		NamespaceScope CapabilityNamespaces `json:"namespaceScope"`
		Tools          []string             `json:"tools"`
	}
	session := s.clusters.Session(rec.ClusterID)
	tools := make([]string, 0, len(view.Tools))
	for _, t := range view.Tools {
		tools = append(tools, string(t))
	}
	namespaceScope := CapabilityNamespaces{Mode: "explicit", Allowed: append([]string(nil), view.Namespaces...)}
	if rec.AllNamespaces {
		namespaceScope = CapabilityNamespaces{Mode: "all", Allowed: []string{}}
	}
	return success(map[string]any{
		"schemaVersion": domain.McpSchemaVersion,
		"clusters": []item{{
			ClusterID:      view.ClusterID,
			ClusterName:    view.ClusterName,
			Environment:    view.Environment,
			State:          string(session.State),
			Namespaces:     view.Namespaces,
			NamespaceScope: namespaceScope,
			Tools:          tools,
		}},
	})
}

type listParams struct {
	ClusterID string `json:"clusterId"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Limit     int    `json:"limit,omitempty"`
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
	if p.Namespace == "_all" {
		return fail(contract.ErrInvalidInput, `_all is not a supported namespace; use an all_namespaces grant and omit namespace where the tool contract permits it`)
	}
	limit, err := effectivePageLimit(p.Limit)
	if err != nil {
		return fail(contract.ErrInvalidInput, "invalid limit")
	}
	id, resp := s.resolveIdentity(rec, p.Kind)
	if !resp.OK {
		return resp
	}
	if id.Kind == domain.KindNamespace {
		return s.listNamespaces(ctx, rec, id, p, limit)
	}
	nsScope := ""
	if authz.IsClusterScopedInventoryKind(id.Kind) {
		if p.Namespace != "" {
			return fail(contract.ErrInvalidInput, fmt.Sprintf("%s are cluster-scoped; omit namespace", id.Kind))
		}
		nsScope = "cluster"
	} else {
		if !rec.NamespaceAllowed(p.Namespace) {
			return fail(contract.ErrForbiddenScope, "namespace not granted")
		}
		nsScope = "ns:" + p.Namespace
	}

	binding := s.cursorBinding(rec, id, nsScope, limit)
	state, err := s.resolveCursor(rec, binding, p.Cursor)
	if err != nil {
		return fail(contract.ErrInvalidInput, "invalid cursor")
	}
	if buffered, ok := s.serveBufferedOverflow(rec, binding, state, limit); ok {
		return buffered
	}

	kind := id.Kind
	objs, nextContinue, err := s.resources.PageList(ctx, rec.ClusterID, kind, resources.PageListOptions{
		Namespace: p.Namespace,
		Limit:     int64(limit),
		Continue:  state.KubeContinue,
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
	info, _ := s.clusters.LookupKind(rec.ClusterID, kind)
	projScope := s.projectionScope(rec)
	items := make([]export.ResourceSummary, 0, len(objs))
	for _, obj := range objs {
		items = append(items, export.SummaryFromObjectScoped(info, obj, projScope))
	}
	return s.encodeListPage(rec, binding, items, grant.CursorState{KubeContinue: nextContinue}, "complete")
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
		return failErr(err)
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}
	if p := mustUnmarshalRef(raw); p.ExpectedUID != "" && string(obj.GetUID()) != p.ExpectedUID {
		return fail(contract.ErrResourceIdentityMismatch, "object uid changed")
	}
	info, _ := s.clusters.LookupKind(rec.ClusterID, ref.Kind)
	return success(export.SummaryFromObjectScoped(info, obj, s.projectionScope(rec)))
}

func (s *Service) explain(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	ref, resp := s.parseRef(rec, raw)
	if !resp.OK {
		return resp
	}
	if err := authz.AuthorizeExplain(rec, ref.Kind); err != nil {
		return fail(contract.ErrWithheldByGrant, err.Error())
	}
	expected := mustUnmarshalRef(raw).ExpectedUID
	if resp := s.verifySubjectUID(ctx, rec, ref, expected); !resp.OK {
		return resp
	}
	report, err := s.incident.ExplainScoped(ctx, rec.ClusterID, ref, s.explainScope(rec))
	if err != nil {
		return failErr(err)
	}
	if resp := s.verifySubjectUID(ctx, rec, ref, expected); !resp.OK {
		return resp
	}
	return success(export.ExplainFromReport(report))
}

// verifySubjectUID re-reads the exact subject and rejects the call when the
// caller pinned a UID that no longer names it. A recreated object with the
// same name is a different resource, so no evidence about it is collected or
// exported. An empty expected UID (omitted or "") asserts nothing and skips
// the read; the tool's own collection then reports a missing subject.
func (s *Service) verifySubjectUID(ctx context.Context, rec *grant.Record, ref domain.ResourceRef, expected string) Response {
	if expected == "" {
		return Response{OK: true}
	}
	_, resp := s.resolveSubject(ctx, rec, ref, expected)
	return resp
}

// resolveSubject always reads the subject, so a missing object fails with
// not_found before any lookup that would otherwise describe it, and returns
// its UID for export. Call only after the reference is authorized: the read
// must never reveal whether an unauthorized object exists.
func (s *Service) resolveSubject(ctx context.Context, rec *grant.Record, ref domain.ResourceRef, expected string) (string, Response) {
	obj, err := s.resources.Get(ctx, rec.ClusterID, ref)
	if err != nil {
		return "", failErr(err)
	}
	if ctx.Err() != nil {
		return "", failErr(ctx.Err())
	}
	if !s.grantStillValid(rec) {
		return "", failErr(incident.ErrGrantNoLongerValid)
	}
	uid := string(obj.GetUID())
	if expected != "" && uid != expected {
		return "", fail(contract.ErrResourceIdentityMismatch, "object uid changed")
	}
	return uid, Response{OK: true}
}

// explainScope derives Explain's evidence authorization from the grant alone.
// Every related source needs its own permission; none is implied by the root.
func (s *Service) explainScope(rec *grant.Record) incident.Scope {
	return incident.Scope{
		NamespaceScoped: !rec.ClusterScopedReads(),
		Grant: &incident.GrantScope{
			AllowKind: func(kind domain.Kind) bool {
				return authz.AuthorizeKind(rec, kind) == nil
			},
			Events:        rec.HasPermission(domain.PermEvents),
			CertHealth:    rec.HasPermission(domain.PermCertHealth) && rec.ClusterScopedReads(),
			NodeCapacity:  authz.AuthorizeNodeCapacity(rec) == nil,
			AllNamespaces: rec.AllNamespaces,
			Metrics: rec.HasPermission(domain.PermMetrics) &&
				authz.AuthorizeKind(rec, domain.KindPod) == nil,
			Alive: func() bool { return s.grantStillValid(rec) },
		},
	}
}

// grantStillValid reports whether rec is still live in the store and bound
// to the cluster's current session.
func (s *Service) grantStillValid(rec *grant.Record) bool {
	if s.grants == nil {
		return false
	}
	if _, ok := s.grants.RecordByID(rec.ID); !ok {
		return false
	}
	return s.clusters != nil && s.clusters.SessionEpoch(rec.ClusterID) == rec.SessionEpoch
}

// resolveIdentity normalizes a caller-supplied kind through the approved
// catalogue, applies the grant's permission, and confirms the cluster serves
// exactly the approved (apiGroup, resource).
func (s *Service) resolveIdentity(rec *grant.Record, raw string) (authz.ResourceIdentity, Response) {
	id, err := authz.NormalizeResource(raw)
	if err != nil {
		return authz.ResourceIdentity{}, failErr(err)
	}
	if err := authz.AuthorizeKind(rec, id.Kind); err != nil {
		return authz.ResourceIdentity{}, fail(contract.ErrForbiddenScope, err.Error())
	}
	var lookup authz.KindLookup
	if s.clusters != nil {
		lookup = func(kind domain.Kind) (domain.KindInfo, bool) {
			return s.clusters.LookupKind(rec.ClusterID, kind)
		}
	}
	if err := authz.VerifyServedIdentity(id, lookup); err != nil {
		return authz.ResourceIdentity{}, failErr(err)
	}
	return id, Response{OK: true}
}

func (s *Service) parseRef(rec *grant.Record, raw json.RawMessage) (domain.ResourceRef, Response) {
	var p refParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return domain.ResourceRef{}, fail(contract.ErrInvalidInput, "invalid params")
	}
	if p.ClusterID != rec.ClusterID {
		return domain.ResourceRef{}, fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	if p.Namespace == "_all" {
		return domain.ResourceRef{}, fail(contract.ErrInvalidInput, `_all is not a supported namespace for a resource reference`)
	}
	id, resp := s.resolveIdentity(rec, p.Kind)
	if !resp.OK {
		return domain.ResourceRef{}, resp
	}
	if p.Name == "" || len(p.Name) > 253 || strings.TrimSpace(p.Name) != p.Name {
		return domain.ResourceRef{}, fail(contract.ErrInvalidInput, "invalid name")
	}
	switch {
	case authz.IsClusterScopedInventoryKind(id.Kind):
		if p.Namespace != "" {
			return domain.ResourceRef{}, fail(contract.ErrInvalidInput, fmt.Sprintf("%s are cluster-scoped; omit namespace", id.Kind))
		}
		return domain.ResourceRef{Kind: id.Kind, Name: p.Name}, Response{OK: true}
	case id.Kind == domain.KindNamespace:
		if p.Namespace != "" && p.Namespace != p.Name {
			if !rec.NamespaceAllowed(p.Namespace) {
				return domain.ResourceRef{}, fail(contract.ErrForbiddenScope, "namespace not granted")
			}
			return domain.ResourceRef{}, fail(contract.ErrInvalidInput, "namespaces are not namespaced; omit namespace or match name")
		}
		if !rec.NamespaceAllowed(p.Name) {
			return domain.ResourceRef{}, fail(contract.ErrForbiddenScope, "namespace not granted")
		}
		return domain.ResourceRef{Kind: domain.KindNamespace, Name: p.Name}, Response{OK: true}
	default:
		if !rec.NamespaceAllowed(p.Namespace) {
			return domain.ResourceRef{}, fail(contract.ErrForbiddenScope, "namespace not granted")
		}
		return domain.ResourceRef{Kind: id.Kind, Namespace: p.Namespace, Name: p.Name}, Response{OK: true}
	}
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

func auditFieldsFromMetrics(raw json.RawMessage) (ns, kind string) {
	var p metricsParams
	_ = json.Unmarshal(raw, &p)
	return p.Namespace, p.Kind
}

func mustUnmarshalRef(raw json.RawMessage) refParams {
	var p refParams
	_ = json.Unmarshal(raw, &p)
	return p
}
