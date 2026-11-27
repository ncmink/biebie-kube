package grant

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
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

// Store holds active grants and token files on disk.
type Store struct {
	mu     sync.RWMutex
	grants map[string]*Record
	dir    string
}

// NewStore prepares grant storage under dir (0700).
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{grants: make(map[string]*Record), dir: dir}, nil
}

// Create issues a new grant from user input.
func (s *Store) Create(in domain.McpGrantInput, sessionEpoch string) (domain.McpGrant, []byte, error) {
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

	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return domain.McpGrant{}, nil, err
	}

	id := "mcp_" + uuid.NewString()
	now := time.Now().UTC()

	mode := in.AccessMode
	if mode == "" {
		mode = domain.McpAccessObserve
	}
	rec := &Record{
		ID:              id,
		ContractVersion: domain.McpGrantContractVersion,
		Token:           token,
		ClientLabel:     in.ClientLabel,
		ClientPreset:    in.ClientPreset,
		ClusterID:       in.ClusterID,
		SessionEpoch:    sessionEpoch,
		Namespaces:      make(map[string]struct{}, len(in.Namespaces)),
		AllNamespaces:   in.AllNamespaces,
		Tools:           make(map[domain.McpTool]struct{}, len(tools)),
		Capabilities:    make(map[domain.McpCapability]struct{}, len(in.Capabilities)),
		Permissions:     make(map[domain.McpResourcePermissionID]struct{}, len(in.Permissions)),
		AccessMode:      mode,
		ProductionAck:   in.ProductionAck,
		CreatedAt:       now,
		ExpiresAt:       now.Add(lifetime),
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
	rec.Cursors = NewCursors(token)

	if err := s.writeToken(id, token); err != nil {
		return domain.McpGrant{}, nil, err
	}

	s.mu.Lock()
	s.grants[id] = rec
	s.mu.Unlock()

	view := s.toView(rec)
	return view, token, nil
}

func (s *Store) writeToken(id string, token []byte) error {
	path := filepath.Join(s.dir, id+".token")
	encoded := base64.StdEncoding.EncodeToString(token)
	return os.WriteFile(path, []byte(encoded+"\n"), 0o600)
}

func (s *Store) removeToken(id string) {
	_ = os.Remove(filepath.Join(s.dir, id+".token"))
}

// Revoke removes a grant.
func (s *Store) Revoke(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.grants[id]
	if !ok {
		return false
	}
	rec.Revoked = true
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
		delete(s.grants, id)
		s.removeToken(id)
		ids = append(ids, id)
	}
	return ids
}

// Close removes all grants and token files.
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.grants {
		s.removeToken(id)
	}
	s.grants = make(map[string]*Record)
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

// Authorize resolves a bearer token to a live grant.
func (s *Store) Authorize(token []byte) (*Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	for _, rec := range s.grants {
		if len(rec.Token) != len(token) {
			continue
		}
		match := true
		for i := range token {
			if rec.Token[i] != token[i] {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if !rec.Alive(now) {
			return nil, fmt.Errorf("grant expired")
		}
		rec.LastAccessAt = now
		return rec, nil
	}
	return nil, fmt.Errorf("grant not found")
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

// RecordByID returns the live grant record for internal dispatch (includes token).
func (s *Store) RecordByID(id string) (*Record, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.grants[id]
	if !ok || !rec.Alive(time.Now().UTC()) {
		return nil, false
	}
	return rec, true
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
	if !rec.LastAccessAt.IsZero() {
		t := rec.LastAccessAt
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
		ProductionAck:      rec.ProductionAck,
		CreatedAt:          rec.CreatedAt,
		ExpiresAt:          rec.ExpiresAt,
		LastAccessAt:       last,
		RemainingLifetimeS: remaining,
	}
}

// RevokeAll removes every active grant.
func (s *Store) RevokeAll() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id := range s.grants {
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

// TokenHex is for diagnostics only.
func TokenHex(token []byte) string { return hex.EncodeToString(token) }