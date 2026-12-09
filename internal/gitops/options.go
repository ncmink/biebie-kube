package gitops

import (
	"regexp"
	"strings"
)

// fullCommit matches a complete SHA-1 or SHA-256 object name. Abbreviated
// hashes are not pinned: a mirror may resolve them to a different object
// than the Application's controller does.
var fullCommit = regexp.MustCompile(`^([0-9a-fA-F]{40}|[0-9a-fA-F]{64})$`)

// revisionPinned reports whether requested names exactly the resolved commit.
func revisionPinned(requested, commit string) bool {
	return fullCommit.MatchString(requested) && strings.EqualFold(requested, commit)
}

// CompareOptions tunes manifest search and enrichment for callers such as MCP.
type CompareOptions struct {
	// CacheOnly refuses clone/fetch and uses an existing local mirror only.
	CacheOnly bool
	// SkipHPAEnrichment avoids listing HPAs when the caller lacks permission.
	SkipHPAEnrichment bool
}
