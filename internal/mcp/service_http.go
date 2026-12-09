package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/httptransport"
)

// SetRemoteHTTP wires loopback HTTP settings and listener.
func (s *Service) SetRemoteHTTP(settings domain.McpRemoteSettings) {
	s.remoteSettings = settings
	if s.httpSrv != nil {
		s.httpSrv.SetConfig(httptransport.FromDomain(settings))
	}
}

// RemoteHTTPSettings returns persisted remote settings with defaults.
func (s *Service) RemoteHTTPSettings() domain.McpRemoteSettings {
	return applyRemoteDefaults(s.remoteSettings)
}

// StartRemoteHTTP enables the loopback Streamable HTTP listener.
func (s *Service) StartRemoteHTTP() error {
	s.remoteMu.Lock()
	defer s.remoteMu.Unlock()
	if !s.remoteSettings.HttpEnabled {
		s.stopRemoteLocked()
		return nil
	}
	if s.httpSrv == nil {
		cfg := httptransport.FromDomain(s.remoteSettings)
		s.httpSrv = httptransport.NewServer(s, cfg)
	}
	if err := s.httpSrv.Start(); err != nil {
		return err
	}
	return nil
}

// StopRemoteHTTP shuts down the loopback listener.
func (s *Service) StopRemoteHTTP() {
	s.remoteMu.Lock()
	defer s.remoteMu.Unlock()
	s.stopRemoteLocked()
}

func (s *Service) stopRemoteLocked() {
	if s.httpSrv != nil {
		s.httpSrv.Stop()
	}
}

// RemoteTransportOverview reports remote listener state for the UI.
func (s *Service) RemoteTransportOverview() domain.McpRemoteTransportOverview {
	settings := applyRemoteDefaults(s.remoteSettings)
	cfg := httptransport.FromDomain(settings)
	out := domain.McpRemoteTransportOverview{
		ListenHost:      cfg.Host,
		ListenPort:      cfg.Port,
		HttpEnabled:     settings.HttpEnabled,
		PublicHTTPSHost: settings.PublicHTTPSHost,
		LocalEndpoint:   httptransport.LocalEndpointURL(cfg),
		PublicEndpoint:  httptransport.PublicEndpointURL(settings.PublicHTTPSHost),
	}
	if !settings.HttpEnabled {
		out.State = domain.McpRemoteDisabled
		return out
	}
	if s.httpSrv == nil {
		out.State = domain.McpRemoteStopped
		return out
	}
	state, problem := s.httpSrv.State()
	out.State = state
	out.Problem = problem
	return out
}

// AuthorizeHTTPBearer implements httptransport.Gateway.
func (s *Service) AuthorizeHTTPBearer(token string) (publicationID string, expiresUnix int64, secret []byte, err error) {
	secret, err = httptransport.DecodeBearerSecret(token)
	if err != nil {
		return "", 0, nil, err
	}
	if s.grants != nil && s.grants.MatchesLocalToken(secret) {
		return "", 0, nil, errors.New("credential not valid for remote transport")
	}
	rec, pubID, err := s.AuthorizeRemote(secret)
	if err != nil {
		return "", 0, nil, err
	}
	return pubID, rec.ExpiresAt.Unix(), secret, nil
}

// DispatchRemote implements httptransport.Gateway.
func (s *Service) DispatchRemote(ctx context.Context, secret []byte, tool domain.McpTool, params json.RawMessage) contract.Response {
	return s.HandleRemote(ctx, secret, Request{Tool: tool, Params: params})
}

// HandleRemote serves one remote HTTP tool call.
func (s *Service) HandleRemote(ctx context.Context, secret []byte, req Request) Response {
	rec, pubID, err := s.AuthorizeRemote(secret)
	if err != nil {
		return fail(contract.ErrUnauthorized, "publication is missing or expired")
	}
	return s.dispatch(ctx, rec, req, "http", pubID)
}

func (s *Service) dispatch(ctx context.Context, rec *grant.Record, req Request, transport, pubID string) Response {
	if s.clusters == nil {
		return fail(contract.ErrDesktopUnavailable, "desktop is not ready")
	}
	started := time.Now()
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
			At:            time.Now().UTC(),
			GrantID:       rec.ID,
			PublicationID: pubID,
			Transport:     transport,
			ClientLabel:   rec.ClientLabel,
			Tool:          req.Tool,
			ClusterID:     rec.ClusterID,
			Namespace:     auditNS,
			Kind:          auditKind,
			Outcome:       outcome,
			DurationMs:    time.Since(started).Milliseconds(),
			DenialReason:  denial,
		})
	}()
	if s.clusters.SessionEpoch(rec.ClusterID) != rec.SessionEpoch {
		s.grants.Revoke(rec.ID)
		if s.remote != nil {
			s.remote.RevokeForGrant(rec.ID)
		}
		return fail(contract.ErrStaleEpoch, "cluster session changed")
	}
	if !toolAllowed(rec, req.Tool) {
		return fail(contract.ErrForbiddenScope, "tool not granted")
	}
	if !s.limits.Acquire(rec.ID, time.Now().Add(acquireTimeout)) {
		return fail(contract.ErrBusy, "too many concurrent MCP requests")
	}
	defer s.limits.Release(rec.ID)
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	switch req.Tool {
	case domain.McpToolGetGrantCapabilities:
		resp = s.grantCapabilities(rec)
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
	case domain.McpToolGetRelatedResources:
		auditNS, auditKind = auditFieldsFromRef(req.Params)
		resp = s.getRelatedResources(ctx, rec, req.Params)
	case domain.McpToolGetResourceEvents:
		auditNS, auditKind = auditFieldsFromRef(req.Params)
		resp = s.getResourceEvents(ctx, rec, req.Params)
	case domain.McpToolGetResourceMetrics:
		auditNS, auditKind = auditFieldsFromMetrics(req.Params)
		resp = s.getResourceMetrics(ctx, rec, req.Params)
	case domain.McpToolGetClusterSummary:
		resp = s.getClusterSummary(ctx, rec, req.Params)
	case domain.McpToolGetNodeCapacity:
		resp = s.getNodeCapacity(ctx, rec, req.Params)
	case domain.McpToolGetCertificateHealth:
		resp = s.getCertificateHealth(ctx, rec, req.Params)
	case domain.McpToolGetGitopsStatus:
		resp = s.getGitopsStatus(ctx, rec, req.Params)
	case domain.McpToolGetGitopsDrift:
		resp = s.getGitopsDrift(ctx, rec, req.Params)
	default:
		resp = fail(contract.ErrUnknownTool, "unknown tool")
	}
	if s.clusters.SessionEpoch(rec.ClusterID) != rec.SessionEpoch {
		s.grants.Revoke(rec.ID)
		if s.remote != nil {
			s.remote.RevokeForGrant(rec.ID)
		}
		resp = fail(contract.ErrStaleEpoch, "cluster session changed")
	}
	// A grant revoked or expired while the call ran gets nothing back that
	// was collected under it.
	if resp.OK {
		if _, live := s.grants.RecordByID(rec.ID); !live {
			resp = fail(contract.ErrGrantRevoked, "grant ended during the request")
		}
	}
	return resp
}