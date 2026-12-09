package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadTokenRejectsPathTraversalAndSymlinks(t *testing.T) {
	for _, bad := range []string{"", "../secret", "mcp_../x", "notmcp_123", `mcp_foo\bar`} {
		if _, err := loadToken(bad); err == nil {
			t.Fatalf("expected invalid grantID %q to fail", bad)
		}
	}

	if runtime.GOOS == "windows" {
		return
	}
	tmpCfg := t.TempDir()
	t.Setenv("HOME", tmpCfg)
	t.Setenv("XDG_CONFIG_HOME", tmpCfg)

	// Resolve where loadToken looks under this environment
	mcpDir := filepath.Join(tmpCfg, "biebie-kube-dev", "mcp")
	if runtime.GOOS == "darwin" {
		mcpDir = filepath.Join(tmpCfg, "Library", "Application Support", "biebie-kube-dev", "mcp")
	}
	if err := os.MkdirAll(mcpDir, 0o700); err != nil {
		t.Fatal(err)
	}

	outside := filepath.Join(t.TempDir(), "outside.token")
	if err := os.WriteFile(outside, []byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(mcpDir, "mcp_11111111-1111-1111-1111-111111111111.token")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Fatal(err)
	}

	if _, err := loadToken("mcp_11111111-1111-1111-1111-111111111111"); err == nil {
		t.Fatal("expected loadToken to reject symlinked .token file")
	}
}
