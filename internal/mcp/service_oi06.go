package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/gitops"
	"biebie-kube/internal/incident"
	"biebie-kube/internal/mcp/authz"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/grant"
)

const gitopsSubBudget = 3500 * time.Millisecond

type gitopsStatusParams struct {
	ClusterID   string `json:"clusterId"`
	Namespace   string `json:"namespace,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Name        string `json:"name,omitempty"`
	ExpectedUID string `json:"expectedUid,omitempty"`
}

func (s *Service) getGitopsStatus(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	if err := authz.AuthorizeGitOpsStatus(rec); err != nil {
		return fail(contract.ErrForbiddenScope, err.Error())
	}
	var p gitopsStatusParams
	if err := json.Unmarshal(raw, &p); err != nil || p.ClusterID == "" {
		return fail(contract.ErrInvalidInput, "invalid params")
	}
	if p.ClusterID != rec.ClusterID {
		return fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	if s.argocd == nil {
		return fail(contract.ErrDesktopUnavailable, "gitops status is unavailable")
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}

	opts := export.GitOpsStatusOptions{
		NamespaceFilter: strings.TrimSpace(p.Namespace),
		AllowAppNS:      rec.NamespaceAllowed,
		ExposeSources:   rec.HasPermission(domain.PermGitOpsDrift),
	}

	if strings.TrimSpace(p.Kind) != "" || strings.TrimSpace(p.Name) != "" {
		if strings.TrimSpace(p.Kind) == "" || strings.TrimSpace(p.Name) == "" {
			return fail(contract.ErrInvalidInput, "kind, namespace and name are required for ownership mode")
		}
		ref, resp := s.parseRef(rec, raw)
		if !resp.OK {
			return resp
		}
		if err := authz.AuthorizeKind(rec, ref.Kind); err != nil {
			return fail(contract.ErrWithheldByGrant, err.Error())
		}
		uid, resp := s.resolveSubject(ctx, rec, ref, p.ExpectedUID)
		if !resp.OK {
			return resp
		}
		own, err := s.argocd.Ownership(ctx, rec.ClusterID, ref)
		if err != nil {
			return failErr(err)
		}
		if ctx.Err() != nil {
			return failErr(ctx.Err())
		}
		if _, resp := s.resolveSubject(ctx, rec, ref, uid); !resp.OK {
			return resp
		}
		payload := export.GitOpsStatusFromOwnership(rec.ClusterID, own, opts)
		payload.Ownership.Subject.UID = uid
		payload.SessionEpoch = rec.SessionEpoch
		if !s.grantStillValid(rec) {
			return failErr(incident.ErrGrantNoLongerValid)
		}
		return success(payload)
	}

	rows, err := s.argocd.ApplicationSummaries(ctx, rec.ClusterID)
	installed := err == nil || len(rows) > 0
	if err != nil {
		return failErr(err)
	}
	payload := export.GitOpsStatusFromApplications(rec.ClusterID, rows, opts, installed)
	payload.SessionEpoch = rec.SessionEpoch
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}
	return success(payload)
}

func (s *Service) getGitopsDrift(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	if err := authz.AuthorizeGitOpsDrift(rec); err != nil {
		return fail(contract.ErrForbiddenScope, err.Error())
	}
	ref, resp := s.parseRef(rec, raw)
	if !resp.OK {
		return resp
	}
	p := mustUnmarshalRef(raw)
	if p.ClusterID != "" && p.ClusterID != rec.ClusterID {
		return fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	if err := authz.AuthorizeKind(rec, ref.Kind); err != nil {
		return fail(contract.ErrWithheldByGrant, err.Error())
	}
	if err := authz.AuthorizeGitOpsDriftSubject(ref.Kind); err != nil {
		return fail(contract.ErrForbiddenScope, err.Error())
	}
	uid, resp := s.resolveSubject(ctx, rec, ref, p.ExpectedUID)
	if !resp.OK {
		return resp
	}
	if s.gitops == nil {
		return fail(contract.ErrDesktopUnavailable, "gitops drift is unavailable")
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}

	subCtx, cancel := context.WithTimeout(ctx, gitopsSubBudget)
	defer cancel()

	compareOpts := gitops.CompareOptions{
		CacheOnly:         true,
		SkipHPAEnrichment: authz.AuthorizeKind(rec, domain.KindHorizontalPodAutoscaler) != nil,
	}
	state, err := s.gitops.CompareWithOptions(subCtx, rec.ClusterID, ref, compareOpts)
	if err != nil {
		return failErr(err)
	}
	if subCtx.Err() != nil {
		return failErr(subCtx.Err())
	}
	if _, resp := s.resolveSubject(ctx, rec, ref, uid); !resp.OK {
		return resp
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}

	exposeHPA := authz.AuthorizeKind(rec, domain.KindHorizontalPodAutoscaler) == nil
	payload := export.GitOpsDriftFromSource(rec.ClusterID, state, exposeHPA)
	payload.Subject.UID = uid
	payload.SessionEpoch = rec.SessionEpoch
	rawJSON, _ := json.Marshal(payload)
	if len(rawJSON) > maxResultBytes {
		payload.Truncated = true
		payload.Coverage.State = "partial"
	}
	return success(payload)
}
