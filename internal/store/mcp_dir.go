package store

import (
	"fmt"
	"os"
	"path/filepath"
)

// McpDataDir is the grant and bridge state directory (0700).
func McpDataDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve configuration directory: %w", err)
	}
	return filepath.Join(dir, appDataDirName, "mcp"), nil
}