package main

import (
	"context"
	"errors"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp"
	"biebie-kube/internal/store"
)

var errNoMCP = errors.New("MCP is unavailable")

// McpService exposes Agent Access management to the UI.
type McpService struct{ core *Core }

func (s *McpService) ServiceName() string { return "McpService" }

func (s *McpService) McpEnabled(ctx context.Context) bool {
	if s.core.mcp == nil {
		return false
	}
	return s.core.mcp.Enabled()
}

func (s *McpService) SetMcpEnabled(ctx context.Context, enabled bool) error {
	if s.core.mcp == nil {
		return nil
	}
	s.core.mcp.SetEnabled(enabled)
	return describe(s.core.store.Update(func(d *store.Data) error {
		d.McpEnabled = enabled
		return nil
	}))
}

func (s *McpService) McpOverview(ctx context.Context) domain.McpOverview {
	if s.core.mcp == nil {
		return domain.McpOverview{}
	}
	return s.core.mcp.Overview(mcp.LocateHelper())
}

func (s *McpService) McpPermissionCatalog(ctx context.Context) []domain.McpPermissionGroup {
	if s.core.mcp == nil {
		return nil
	}
	return s.core.mcp.PermissionCatalog()
}

func (s *McpService) ListMcpGrants(ctx context.Context) []domain.McpGrant {
	if s.core.mcp == nil {
		return nil
	}
	return s.core.mcp.ListGrants()
}

func (s *McpService) CreateMcpGrant(ctx context.Context, in domain.McpGrantInput) (domain.McpGrant, error) {
	if s.core.mcp == nil {
		return domain.McpGrant{}, describe(errNoMCP)
	}
	out, err := s.core.mcp.CreateGrant(in)
	return out, describe(err)
}

func (s *McpService) RevokeMcpGrant(ctx context.Context, id string) bool {
	if s.core.mcp == nil {
		return false
	}
	return s.core.mcp.RevokeGrant(id)
}

func (s *McpService) RevokeAllMcpGrants(ctx context.Context) int {
	if s.core.mcp == nil {
		return 0
	}
	return s.core.mcp.RevokeAll()
}

func (s *McpService) ListMcpActivity(ctx context.Context) []domain.McpActivityEntry {
	if s.core.mcp == nil {
		return nil
	}
	return s.core.mcp.Activity()
}

func (s *McpService) McpClientConfig(ctx context.Context, grantID string) (domain.McpClientConfig, error) {
	if s.core.mcp == nil {
		return domain.McpClientConfig{}, describe(errNoMCP)
	}
	helper := mcp.LocateHelper()
	if !helper.Usable() {
		return domain.McpClientConfig{}, describe(errors.New(helper.Problem))
	}
	cfg, err := s.core.mcp.ClientConfig(grantID, helper.Path)
	if err != nil {
		return domain.McpClientConfig{}, describe(err)
	}
	return cfg, nil
}

func (s *McpService) IssueMcpLocalCredential(ctx context.Context, grantID string) (domain.McpGrant, error) {
	if s.core.mcp == nil {
		return domain.McpGrant{}, describe(errNoMCP)
	}
	out, err := s.core.mcp.IssueLocalCredential(grantID)
	return out, describe(err)
}

func (s *McpService) RevokeMcpLocalCredential(ctx context.Context, grantID string) bool {
	if s.core.mcp == nil {
		return false
	}
	return s.core.mcp.RevokeLocalCredential(grantID)
}

func (s *McpService) ListMcpRemotePublications(ctx context.Context) []domain.McpRemotePublication {
	if s.core.mcp == nil {
		return nil
	}
	return s.core.mcp.ListRemotePublications()
}

func (s *McpService) EnableMcpRemotePublication(ctx context.Context, in domain.McpRemotePublicationInput) (domain.McpRemotePublicationCreated, error) {
	if s.core.mcp == nil {
		return domain.McpRemotePublicationCreated{}, describe(errNoMCP)
	}
	out, err := s.core.mcp.EnableRemotePublication(in)
	return out, describe(err)
}

func (s *McpService) RotateMcpRemotePublication(ctx context.Context, publicationID string) (domain.McpRemotePublicationCreated, error) {
	if s.core.mcp == nil {
		return domain.McpRemotePublicationCreated{}, describe(errNoMCP)
	}
	out, err := s.core.mcp.RotateRemotePublication(publicationID)
	return out, describe(err)
}

func (s *McpService) RevokeMcpRemotePublication(ctx context.Context, publicationID string) bool {
	if s.core.mcp == nil {
		return false
	}
	return s.core.mcp.RevokeRemotePublication(publicationID)
}

func (s *McpService) McpRemoteSettings(ctx context.Context) domain.McpRemoteSettings {
	if s.core.mcp == nil {
		return domain.McpRemoteSettings{}
	}
	return s.core.mcp.RemoteHTTPSettings()
}

func (s *McpService) SetMcpRemoteSettings(ctx context.Context, settings domain.McpRemoteSettings) error {
	if s.core.mcp == nil {
		return nil
	}
	if err := s.core.store.Update(func(d *store.Data) error {
		d.McpRemote = settings
		return nil
	}); err != nil {
		return describe(err)
	}
	s.core.mcp.SetRemoteHTTP(settings)
	if settings.HttpEnabled {
		return describe(s.core.mcp.StartRemoteHTTP())
	}
	s.core.mcp.StopRemoteHTTP()
	return nil
}

func (s *McpService) McpRemoteTransportOverview(ctx context.Context) domain.McpRemoteTransportOverview {
	if s.core.mcp == nil {
		return domain.McpRemoteTransportOverview{}
	}
	return s.core.mcp.RemoteTransportOverview()
}