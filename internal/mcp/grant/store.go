package grant

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/permissions"
)

const defaultLifetime = 30 * time.Minute

// Store holds active in-memory grants and optional local bridge `.token` files on disk.
type Store struct {
	mu      sync.RWMutex
	grants  map[string]*Record
	dir     string
	lock    *instanceLock
	cleanup CleanupReport
}

// NewStore prepares grant storage under dir (0700), acquires an instance-level
// advisory lock when possible, and safely sweeps abandoned `mcp_<uuid>.token`
// files only when no other desktop instance owns dir.
func NewStore(dir string) (*Store, error) {
	if err := verifyDirectoryNotSymlink(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := verifyDirectoryNotSymlink(dir); err != nil {
		return nil, err
	}

	s := &Store{
		grants: make(map[string]*Record),
		dir:    dir,
	}

	lk, owned, lockErr := acquireInstanceLock(dir)
	switch {
	case lockErr != nil:
		s.cleanup = CleanupReport{
			InstanceOwned:  false,
			DeferredReason: "could not verify MCP directory lock ownership",
		}
	case !owned:
		s.cleanup = CleanupReport{
			InstanceOwned:  false,
			DeferredReason: "another Biebie Kube instance owns this MCP directory; deferred token cleanup",
		}
	default:
		s.lock = lk
		s.cleanup = sweepAbandonedTokens(dir, nil)
	}

	return s, nil
}

// CleanupStatus returns sanitized startup token cleanup counts.
func (s *Store) CleanupStatus() CleanupReport {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cleanup
}

// resolveIssueLocal determines whether a local stdio bridge credential should
// be generated for in. Legacy callers that omit both CredentialMode and
// IssueLocalToken retain local credential issuance.
func resolveIssueLocal(in domain.McpGrantInput) (bool, error) {
	switch in.CredentialMode {
	case "":
		if in.IssueLocalToken != nil {
			return *in.IssueLocalToken, nil
		}
		return true, nil
	case domain.McpCredentialModeLocal:
		if in.IssueLocalToken != nil && !*in.IssueLocalToken {
			return false, fmt.Errorf("conflicting credential mode and issueLocalToken")
		}
		return true, nil
	case domain.McpCredentialModeRemote:
		if in.IssueLocalToken != nil && *in.IssueLocalToken {
			return false, fmt.Errorf("conflicting credential mode and issueLocalToken")
		}
		return false, nil
	default:
		return false, fmt.Errorf("invalid credential mode %q", in.CredentialMode)
	}
}

// Create issues a new authorization grant from user input.
// When local credential issuance is disabled (`CredentialMode == "remote"` or `IssueLocalToken == false`),
// no local bridge secret is generated and no `mcp_<id>.token` file is written.
func (s *Store) Create(in domain.McpGrantInput, sessionEpoch string) (domain.McpGrant, []byte, error) {
	issueLocal, err := resolveIssueLocal(in)
	if err != nil {
		return domain.McpGrant{}, nil, err
	}
	if in.ClusterID == "" {
		return domain.McpGrant{}, nil, fmt.Errorf("cluster id is required")
	}
	if !in.DataSharingAck {
		return domain.McpGrant{}, nil, fmt.Errorf("data sharing acknowledgement is required")
	}
	if in.AllNamespaces {
		has := false
		for _, c := range in.Capabilities {
			if c == domain.McpCapAllNamespaces {
				has = true
				break
			}
		}
		if !has {
			return domain.McpGrant{}, nil, fmt.Errorf("all namespaces requires explicit opt-in")
		}
	} else if len(in.Namespaces) == 0 {
		return domain.McpGrant{}, nil, fmt.Errorf("at least one namespace is required")
	}
	if len(in.Permissions) == 0 {
		return domain.McpGrant{}, nil, fmt.Errorf("at least one resource permission is required")
	}
	implemented := permissions.ImplementedSet()
	for _, p := range in.Permissions {
		def, ok := implemented[p]
		if !ok {
			return domain.McpGrant{}, nil, fmt.Errorf("permission %q is not available", p)
		}
		if def.ClusterScoped && !capabilitySet(in.Capabilities).has(domain.McpCapClusterScopedInventory) {
			return domain.McpGrant{}, nil, fmt.Errorf("permission %q requires cluster-scoped opt-in", p)
		}
	}
	tools := in.Tools
	if len(tools) == 0 {
		tools = []domain.McpTool{
			domain.McpToolListSharedClusters,
			domain.McpToolListResources,
			domain.McpToolGetResourceSummary,
			domain.McpToolExplainResource,
		}
	}
	lifetime := defaultLifetime
	if in.LifetimeMin > 0 {
		okLifetime := false
		for _, m := range permissions.AllowedLifetimesMinutes {
			if in.LifetimeMin == m {
				okLifetime = true
				lifetime = time.Duration(m) * time.Minute
				break
			}
		}
		if !okLifetime {
			return domain.McpGrant{}, nil, fmt.Errorf("invalid grant lifetime")
		}
	}

	// Cursor HMAC key is strictly internal and distinct from any transport secret,
	// so remote-only grants still bind pagination cursors without minting a local token.
	cursorSecret := make([]byte, 32)
	if _, err := rand.Read(cursorSecret); err != nil {
		return domain.McpGrant{}, nil, err
	}

	var token []byte
	if issueLocal {
		token = make([]byte, 32)
		if _, err := rand.Read(token); err != nil {
			return domain.McpGrant{}, nil, err
		}
	}

	id := "mcp_" + uuid.NewString()
	now := time.Now().UTC()

	mode := in.AccessMode
	if mode == "" {
		mode = domain.McpAccessObserve
	}
	rec := &Record{
		ID:                 id,
		ContractVersion:    domain.McpGrantContractVersion,
		HasLocalCredential: issueLocal,
		Token:              token,
		ClientLabel:        in.ClientLabel,
		ClientPreset:       in.ClientPreset,
		ClusterID:          in.ClusterID,
		SessionEpoch:       sessionEpoch,
		Namespaces:         make(map[string]struct{}, len(in.Namespaces)),
		AllNamespaces:      in.AllNamespaces,
		Tools:              make(map[domain.McpTool]struct{}, len(tools)),
		Capabilities:       make(map[domain.McpCapability]struct{}, len(in.Capabilities)),
		Permissions:        make(map[domain.McpResourcePermissionID]struct{}, len(in.Permissions)),
		AccessMode:         mode,
		ProductionAck:      in.ProductionAck,
		CreatedAt:          now,
		ExpiresAt:          now.Add(lifetime),
	}
	for _, ns := range in.Namespaces {
		rec.Namespaces[ns] = struct{}{}
	}
	for _, tool := range tools {
		rec.Tools[tool] = struct{}{}
	}
	for _, p := range in.Permissions {
		rec.Permissions[p] = struct{}{}
	}
	for _, cap := range in.Capabilities {
		rec.Capabilities[cap] = struct{}{}
	}
	rec.Cursors = NewCursors(cursorSecret)

	if issueLocal {
		if err := s.writeToken(id, token); err != nil {
			return domain.McpGrant{}, nil, err
		}
	}

	s.mu.Lock()
	s.grants[id] = rec
	s.mu.Unlock()

	view := s.toView(rec)
	return view, token, nil
}

// IssueLocalCredential explicitly mints a local stdio bridge credential for an
// active grant that does not currently hold one (explicit dual-transport opt-in).
func (s *Store) IssueLocalCredential(id string) (domain.McpGrant, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	rec, ok := s.grants[id]
	if !ok || !rec.Alive(now) {
		return domain.McpGrant{}, nil, fmt.Errorf("grant not found")
	}
	if rec.HasLocalCredential && len(rec.Token) > 0 {
		return domain.McpGrant{}, nil, fmt.Errorf("local stdio credential already exists for this grant")
	}

	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return domain.McpGrant{}, nil, err
	}
	if err := s.writeToken(id, token); err != nil {
		return domain.McpGrant{}, nil, err
	}

	rec.Token = token
	rec.HasLocalCredential = true
	return s.toView(rec), token, nil
}

// RevokeLocalCredential revokes only the local stdio bridge credential for id,
// removing `mcp_<id>.token` while preserving the authorization grant (and any
// remote publications bound to it).
func (s *Store) RevokeLocalCredential(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.grants[id]
	if !ok || !rec.HasLocalCredential {
		return false
	}
	zeroBytes(rec.Token)
	rec.Token = nil
	rec.HasLocalCredential = false
	s.removeToken(id)
	return true
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// InstanceOwned reports whether this store holds the MCP directory lock. Only
// the owning instance may write credential files or publish a bridge endpoint.
func (s *Store) InstanceOwned() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lock != nil
}

// ErrNotInstanceOwner is returned when a desktop instance that does not hold
// instance.lock attempts to write local credential material.
var ErrNotInstanceOwner = errors.New("another Biebie Kube instance owns the MCP directory")

func (s *Store) writeToken(id string, token []byte) error {
	if s.lock == nil {
		return ErrNotInstanceOwner
	}
	if err := verifyDirectoryNotSymlink(s.dir); err != nil {
		return err
	}
	path := filepath.Join(s.dir, id+".token")
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("refusing to write token through symbolic link")
		}
		if !info.Mode().IsRegular() {
			return errors.New("refusing to overwrite non-regular token path")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(token)
	return os.WriteFile(path, []byte(encoded+"\n"), 0o600)
}

func (s *Store) removeToken(id string) {
	if !isRecognizedTokenFilename(id + ".token") {
		return
	}
	path := filepath.Join(s.dir, id+".token")
	info, err := os.Lstat(path)
	if err != nil {
		return
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return
	}
	_ = os.Remove(path)
}

// Revoke removes a grant and any local bridge credential bound to it.
func (s *Store) Revoke(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.grants[id]
	if !ok {
		return false
	}
	rec.Revoked = true
	zeroBytes(rec.Token)
	rec.Token = nil
	rec.HasLocalCredential = false
	delete(s.grants, id)
	s.removeToken(id)
	return true
}

// RevokeCluster drops grants tied to a cluster or epoch and returns revoked ids.
func (s *Store) RevokeCluster(clusterID, epoch string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for id, rec := range s.grants {
		if rec.ClusterID != clusterID {
			continue
		}
		if epoch != "" && rec.SessionEpoch != epoch {
			continue
		}
		rec.Revoked = true
		zeroBytes(rec.Token)
		rec.Token = nil
		rec.HasLocalCredential = false
		delete(s.grants, id)
		s.removeToken(id)
		ids = append(ids, id)
	}
	return ids
}

// Close removes all grants and token files and releases the directory lock.
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, rec := range s.grants {
		zeroBytes(rec.Token)
		rec.Token = nil
		rec.HasLocalCredential = false
		s.removeToken(id)
	}
	s.grants = make(map[string]*Record)
	if s.lock != nil {
		s.lock.release()
		s.lock = nil
	}
}

// List returns active grants for the UI.
func (s *Store) List() []domain.McpGrant {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	out := make([]domain.McpGrant, 0, len(s.grants))
	for _, rec := range s.grants {
		if !rec.Alive(now) {
			continue
		}
		out = append(out, s.toView(rec))
	}
	return out
}

// Authorize resolves a local bridge token to a live grant record (without secret bytes).
// Grants without an active local bridge credential (`HasLocalCredential == false`)
// never match on the local bridge.
func (s *Store) Authorize(token []byte) (*Record, error) {
	if len(token) == 0 {
		return nil, fmt.Errorf("grant not found")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	for _, rec := range s.grants {
		if !rec.HasLocalCredential || len(rec.Token) == 0 || len(rec.Token) != len(token) {
			continue
		}
		if subtle.ConstantTimeCompare(rec.Token, token) != 1 {
			continue
		}
		if !rec.Alive(now) {
			return nil, fmt.Errorf("grant expired")
		}
		rec.touchLastAccess(now)
		return rec.cloneWithoutSecrets(), nil
	}
	return nil, fmt.Errorf("grant not found")
}

// MatchesLocalToken reports whether candidate matches any active local bridge
// credential, without updating LastAccessAt or returning the record.
func (s *Store) MatchesLocalToken(candidate []byte) bool {
	if len(candidate) == 0 {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	for _, rec := range s.grants {
		if !rec.HasLocalCredential || len(rec.Token) == 0 || !rec.Alive(now) {
			continue
		}
		if subtle.ConstantTimeCompare(rec.Token, candidate) == 1 {
			return true
		}
	}
	return false
}

func (s *Store) Get(id string) (domain.McpGrant, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.grants[id]
	if !ok || !rec.Alive(time.Now().UTC()) {
		return domain.McpGrant{}, false
	}
	return s.toView(rec), true
}

// RecordByID returns a secret-free view of the live grant record for internal dispatch.
// Local bridge token bytes are never exposed through RecordByID.
func (s *Store) RecordByID(id string) (*Record, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	rec, ok := s.grants[id]
	if !ok || !rec.Alive(now) {
		return nil, false
	}
	return rec.cloneWithoutSecrets(), true
}

// TouchAccess updates LastAccessAt for id (used when a remote request dispatches against id).
func (s *Store) TouchAccess(id string, at time.Time) {
	s.mu.RLock()
	rec, ok := s.grants[id]
	s.mu.RUnlock()
	if ok {
		rec.touchLastAccess(at)
	}
}

func (s *Store) toView(rec *Record) domain.McpGrant {
	ns := make([]string, 0, len(rec.Namespaces))
	for n := range rec.Namespaces {
		ns = append(ns, n)
	}
	tools := make([]domain.McpTool, 0, len(rec.Tools))
	for t := range rec.Tools {
		tools = append(tools, t)
	}
	caps := make([]domain.McpCapability, 0, len(rec.Capabilities))
	for c := range rec.Capabilities {
		caps = append(caps, c)
	}
	var last *time.Time
	if lastAccess := rec.lastAccessTime(); !lastAccess.IsZero() {
		t := lastAccess
		last = &t
	}
	now := time.Now().UTC()
	remaining := int64(rec.ExpiresAt.Sub(now).Seconds())
	if remaining < 0 {
		remaining = 0
	}
	perms := make([]domain.McpResourcePermissionID, 0, len(rec.Permissions))
	for p := range rec.Permissions {
		perms = append(perms, p)
	}
	return domain.McpGrant{
		ID:                 rec.ID,
		ContractVersion:    rec.ContractVersion,
		ClientLabel:        rec.ClientLabel,
		ClientPreset:       rec.ClientPreset,
		ClusterID:          rec.ClusterID,
		SessionEpoch:       rec.SessionEpoch,
		Namespaces:         ns,
		AllNamespaces:      rec.AllNamespaces,
		Tools:              tools,
		Capabilities:       caps,
		Permissions:        perms,
		AccessMode:         rec.AccessMode,
		HasLocalCredential: rec.HasLocalCredential,
		ProductionAck:      rec.ProductionAck,
		CreatedAt:          rec.CreatedAt,
		ExpiresAt:          rec.ExpiresAt,
		LastAccessAt:       last,
		RemainingLifetimeS: remaining,
	}
}

// RevokeAll removes every active grant and its local bridge credential.
func (s *Store) RevokeAll() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, rec := range s.grants {
		rec.Revoked = true
		zeroBytes(rec.Token)
		rec.Token = nil
		rec.HasLocalCredential = false
		s.removeToken(id)
		n++
	}
	s.grants = make(map[string]*Record)
	return n
}

type capabilitySet []domain.McpCapability

func (c capabilitySet) has(want domain.McpCapability) bool {
	for _, cap := range c {
		if cap == want {
			return true
		}
	}
	return false
}

// TokenHex is for test diagnostics only.
func TokenHex(token []byte) string { return hex.EncodeToString(token) }
