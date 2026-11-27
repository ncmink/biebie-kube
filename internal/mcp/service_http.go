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
	if s.grants != nil {
		if _, gerr := s.grants.Authorize(secret); gerr == nil {
			return "", 0, nil, errors.New("credential not valid for remote transport")
		}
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
	if !rec.AllowsTool(req.Tool) {
		return fail(contract.ErrForbiddenScope, "tool not granted")
	}
	deadline := time.Now().Add(5 * time.Second)
	if !s.limits.Acquire(rec.ID, deadline) {
		return fail(contract.ErrBusy, "too many concurrent MCP requests")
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
		if s.remote != nil {
			s.remote.RevokeForGrant(rec.ID)
		}
		resp = fail(contract.ErrStaleEpoch, "cluster session changed")
	}
	return resp
}