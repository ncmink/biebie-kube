package mcp

import (
	"os"
	"path/filepath"
	"strings"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/permissions"
	"biebie-kube/internal/store"
)

// Overview reports Agent Access status for the UI.
func (s *Service) Overview(helperPath string) domain.McpOverview {
	out := domain.McpOverview{
		Enabled:            s.Enabled(),
		Transport:          "stdio → local bridge",
		HelperAvailable:    helperPath != "" && fileExists(helperPath),
		HelperPath:         helperPath,
		McpEnabledGlobally: s.Enabled(),
	}
	if s.grants != nil {
		out.ActiveGrantCount = len(s.grants.List())
	}
	if dir, err := store.McpDataDir(); err == nil {
		if data, err := os.ReadFile(dir + "/endpoint.txt"); err == nil {
			out.BridgeAddress = stringsTrim(string(data))
		}
	}
	return out
}

// PermissionCatalog returns permission groups for the UI.
func (s *Service) PermissionCatalog() []domain.McpPermissionGroup {
	return permissions.Catalog()
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// ClientConfig builds copy-ready helper configuration (no raw token).
func (s *Service) ClientConfig(grantID, helperPath string) (domain.McpClientConfig, bool) {
	if s.grants == nil {
		return domain.McpClientConfig{}, false
	}
	view, ok := s.grants.Get(grantID)
	if !ok {
		return domain.McpClientConfig{}, false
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
	return cfg, true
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

// ResolveHelperPath finds the installed helper next to the desktop binary or in bin/.
func ResolveHelperPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	for _, name := range []string{"biebie-kube-mcp", "biebie-kube-mcp.exe"} {
		p := filepath.Join(dir, name)
		if fileExists(p) {
			return p
		}
	}
	// common dev layout: .../biebie-kube/bin/biebie-kube-mcp
	candidate := filepath.Join(dir, "bin", "biebie-kube-mcp")
	if fileExists(candidate) {
		return candidate
	}
	return ""
}