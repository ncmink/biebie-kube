package grant

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// CleanupReport records sanitized metadata about abandoned local credential cleanup.
// Secret file contents and raw filenames are never included.
type CleanupReport struct {
	InstanceOwned  bool
	RemovedCount   int
	SkippedCount   int
	DeferredReason string
}

// isRecognizedTokenFilename matches strictly `mcp_<uuid>.token` in lowercase/canonical UUID form
// with no path separators.
func isRecognizedTokenFilename(name string) bool {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return false
	}
	if !strings.HasPrefix(name, "mcp_") || !strings.HasSuffix(name, ".token") {
		return false
	}
	rawUUID := strings.TrimSuffix(strings.TrimPrefix(name, "mcp_"), ".token")
	if len(rawUUID) != 36 {
		return false
	}
	_, err := uuid.Parse(rawUUID)
	return err == nil
}

// verifyDirectoryNotSymlink checks that dir (when it already exists) is a real directory
// and not a symbolic link.
func verifyDirectoryNotSymlink(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errors.New("MCP data path is a symbolic link")
	}
	if !info.IsDir() {
		return errors.New("MCP data path is not a directory")
	}
	return nil
}

// sweepAbandonedTokens removes leftover `mcp_<uuid>.token` regular files inside dir
// ONLY after exclusive instance ownership has been established and before any new
// session grants exist in memory.
func sweepAbandonedTokens(dir string, activeIDs map[string]struct{}) CleanupReport {
	report := CleanupReport{InstanceOwned: true}

	if err := verifyDirectoryNotSymlink(dir); err != nil {
		report.InstanceOwned = false
		report.DeferredReason = "MCP directory failed symlink or type verification"
		return report
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return report
		}
		report.DeferredReason = "could not read MCP credential directory"
		return report
	}

	for _, ent := range entries {
		name := ent.Name()
		if !isRecognizedTokenFilename(name) {
			continue
		}
		grantID := strings.TrimSuffix(name, ".token")
		if _, active := activeIDs[grantID]; active {
			continue
		}

		target := filepath.Join(dir, name)
		info, lerr := os.Lstat(target)
		if lerr != nil {
			if !errors.Is(lerr, os.ErrNotExist) {
				report.SkippedCount++
			}
			continue
		}
		// Never follow or delete symlinks or special files (directories, FIFOs, sockets, devices).
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			report.SkippedCount++
			continue
		}

		if rerr := os.Remove(target); rerr != nil {
			if !errors.Is(rerr, os.ErrNotExist) {
				report.SkippedCount++
			}
			continue
		}
		report.RemovedCount++
	}

	return report
}
