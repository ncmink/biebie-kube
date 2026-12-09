package mcp

import (
	"errors"
	"os"
	"strings"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/permissions"
	"biebie-kube/internal/store"
)

// Overview reports Agent Access status for the UI.
func (s *Service) Overview(helper HelperStatus) domain.McpOverview {
	out := domain.McpOverview{
		Enabled:            s.Enabled(),
		Transport:          "stdio → local bridge",
		HelperAvailable:    helper.Usable(),
		HelperPath:         helper.Path,
		HelperProblem:      helper.Problem,
		HelperSearched:     helper.Searched,
		McpEnabledGlobally: s.Enabled(),
	}
	if s.grants != nil {
		out.ActiveGrantCount = len(s.grants.List())
		cleanup := s.grants.CleanupStatus()
		out.CleanedStaleTokens = cleanup.RemovedCount
		out.CleanupDeferredNote = cleanup.DeferredReason
	}
	if dir, err := store.McpDataDir(); err == nil {
		if data, err := os.ReadFile(dir + "/endpoint.txt"); err == nil {
			out.BridgeAddress = stringsTrim(string(data))
		}
	}
	return out
}

// PermissionCatalog returns grantable permission groups for the new-grant UI.
func (s *Service) PermissionCatalog() []domain.McpPermissionGroup {
	return permissions.GrantableCatalog()
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// ClientConfig builds copy-ready helper configuration (no raw token).
// Returns an error when grantID is missing or does not hold an active local bridge credential.
func (s *Service) ClientConfig(grantID, helperPath string) (domain.McpClientConfig, error) {
	if s.grants == nil {
		return domain.McpClientConfig{}, errors.New("grant store is unavailable")
	}
	view, ok := s.grants.Get(grantID)
	if !ok {
		return domain.McpClientConfig{}, errors.New("grant not found")
	}
	if !view.HasLocalCredential {
		return domain.McpClientConfig{}, errors.New("local stdio credential was not issued for this grant")
	}
	args := []string{"--grant", grantID}
	cfg := domain.McpClientConfig{
		GrantID:    grantID,
		HelperPath: helperPath,
		Args:       args,
		ExpiresAt:  view.ExpiresAt,
	}
	cfg.CursorJSON = `{
  "mcpServers": {
    "biebie-kube": {
      "command": "` + escapeJSON(helperPath) + `",
      "args": ["--grant", "` + grantID + `"]
    }
  }
}`
	return cfg, nil
}

func stringsTrim(s string) string { return strings.TrimSpace(s) }

func escapeJSON(s string) string {
	// minimal escape for path strings in generated JSON
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			out = append(out, '\\', '\\')
		} else {
			out = append(out, s[i])
		}
	}
	return string(out)
}
