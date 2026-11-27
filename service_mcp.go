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
	return s.core.mcp.Overview(mcp.ResolveHelperPath())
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
	cfg, ok := s.core.mcp.ClientConfig(grantID, mcp.ResolveHelperPath())
	if !ok {
		return domain.McpClientConfig{}, describe(errors.New("grant not found"))
	}
	return cfg, nil
}