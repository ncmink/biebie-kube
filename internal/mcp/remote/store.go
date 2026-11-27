package remote

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"

	"biebie-kube/internal/domain"
)

const (
	defaultMaxLifetime   = 4 * time.Hour
	absoluteMaxLifetime  = 24 * time.Hour
)

// Store holds remote HTTP bearer credentials for MCP publications.
type Store struct {
	mu     sync.RWMutex
	dir    string
	byID   map[string]*Record
	byGrant map[string]string // grant id → active publication id
}

// Record is one in-memory remote publication.
type Record struct {
	ID          string
	GrantID     string
	Salt        []byte
	SecretHash  []byte
	CreatedAt   time.Time
	ExpiresAt   time.Time
	RotatedAt   time.Time
	RotatedFrom string
	RevokedAt   time.Time
	LastAccess  time.Time
}

// NewStore prepares publication metadata under dir (0700).
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{
		dir:     dir,
		byID:    make(map[string]*Record),
		byGrant: make(map[string]string),
	}
	if err := s.loadMeta(); err != nil {
		return nil, err
	}
	return s, nil
}

type metaFile struct {
	ID          string     `json:"id"`
	GrantID     string     `json:"grantId"`
	Salt        string     `json:"salt"`
	SecretHash  string     `json:"secretHash"`
	CreatedAt   time.Time  `json:"createdAt"`
	ExpiresAt   time.Time  `json:"expiresAt"`
	RotatedAt   *time.Time `json:"rotatedAt,omitempty"`
	RotatedFrom string     `json:"rotatedFrom,omitempty"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
}

func (r *Record) alive(now time.Time) bool {
	if !r.RevokedAt.IsZero() {
		return false
	}
	return now.Before(r.ExpiresAt)
}

func hashSecret(salt, secret []byte) []byte {
	h := sha256.New()
	_, _ = h.Write(salt)
	_, _ = h.Write(secret)
	return h.Sum(nil)
}

func (s *Store) loadMeta() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if filepath.Ext(name) != ".meta" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil {
			continue
		}
		var meta metaFile
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		if meta.RevokedAt != nil {
			continue
		}
		if now.After(meta.ExpiresAt) {
			_ = os.Remove(filepath.Join(s.dir, name))
			continue
		}
		salt, err := base64.RawStdEncoding.DecodeString(meta.Salt)
		if err != nil {
			continue
		}
		secretHash, err := base64.RawStdEncoding.DecodeString(meta.SecretHash)
		if err != nil {
			continue
		}
		rec := &Record{
			ID:          meta.ID,
			GrantID:     meta.GrantID,
			Salt:        salt,
			SecretHash:  secretHash,
			CreatedAt:   meta.CreatedAt,
			ExpiresAt:   meta.ExpiresAt,
			RotatedFrom: meta.RotatedFrom,
		}
		if meta.RotatedAt != nil {
			rec.RotatedAt = *meta.RotatedAt
		}
		s.byID[rec.ID] = rec
		s.byGrant[rec.GrantID] = rec.ID
	}
	return nil
}

func (s *Store) writeMeta(rec *Record) error {
	path := filepath.Join(s.dir, rec.ID+".meta")
	var rotatedAt *time.Time
	if !rec.RotatedAt.IsZero() {
		t := rec.RotatedAt
		rotatedAt = &t
	}
	meta := metaFile{
		ID:          rec.ID,
		GrantID:     rec.GrantID,
		Salt:        base64.RawStdEncoding.EncodeToString(rec.Salt),
		SecretHash:  base64.RawStdEncoding.EncodeToString(rec.SecretHash),
		CreatedAt:   rec.CreatedAt,
		ExpiresAt:   rec.ExpiresAt,
		RotatedAt:   rotatedAt,
		RotatedFrom: rec.RotatedFrom,
	}
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func (s *Store) removeMeta(id string) {
	_ = os.Remove(filepath.Join(s.dir, id+".meta"))
}

func mintSecret() ([]byte, string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, "", err
	}
	bearer := domain.McpRemoteBearerPrefix + base64.RawURLEncoding.EncodeToString(secret)
	return secret, bearer, nil
}

func mintSalt() ([]byte, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return salt, nil
}

func clampLifetime(requested time.Duration, grantExpiresAt time.Time) (time.Time, error) {
	now := time.Now().UTC()
	ttl := requested
	if ttl <= 0 {
		ttl = defaultMaxLifetime
	}
	if ttl > absoluteMaxLifetime {
		ttl = absoluteMaxLifetime
	}
	expires := now.Add(ttl)
	if grantExpiresAt.Before(expires) {
		expires = grantExpiresAt
	}
	if !expires.After(now) {
		return time.Time{}, fmt.Errorf("grant has already expired")
	}
	return expires, nil
}

// Create binds a new remote bearer to grantID. grantExpiresAt caps publication TTL.
func (s *Store) Create(grantID string, grantExpiresAt time.Time, requestedTTL time.Duration) (domain.McpRemotePublicationCreated, error) {
	if grantID == "" {
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("grant id is required")
	}
	now := time.Now().UTC()
	expires, err := clampLifetime(requestedTTL, grantExpiresAt)
	if err != nil {
		return domain.McpRemotePublicationCreated{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.byGrant[grantID]; ok {
		if rec := s.byID[id]; rec != nil && rec.alive(now) {
			return domain.McpRemotePublicationCreated{}, fmt.Errorf("remote publication already exists for this grant")
		}
		delete(s.byGrant, grantID)
	}

	secret, bearer, err := mintSecret()
	if err != nil {
		return domain.McpRemotePublicationCreated{}, err
	}
	salt, err := mintSalt()
	if err != nil {
		return domain.McpRemotePublicationCreated{}, err
	}

	id := "rmcp_" + uuid.NewString()
	rec := &Record{
		ID:         id,
		GrantID:    grantID,
		Salt:       salt,
		SecretHash: hashSecret(salt, secret),
		CreatedAt:  now,
		ExpiresAt:  expires,
	}
	if err := s.writeMeta(rec); err != nil {
		return domain.McpRemotePublicationCreated{}, err
	}
	s.byID[id] = rec
	s.byGrant[grantID] = id

	return domain.McpRemotePublicationCreated{
		Publication: s.toViewLocked(rec, now),
		Bearer:      bearer,
	}, nil
}

// Rotate replaces the bearer secret for an active publication.
func (s *Store) Rotate(publicationID string) (domain.McpRemotePublicationCreated, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	rec, ok := s.byID[publicationID]
	if !ok || !rec.alive(now) {
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("publication not found")
	}

	secret, bearer, err := mintSecret()
	if err != nil {
		return domain.McpRemotePublicationCreated{}, err
	}
	salt, err := mintSalt()
	if err != nil {
		return domain.McpRemotePublicationCreated{}, err
	}

	rec.Salt = salt
	rec.SecretHash = hashSecret(salt, secret)
	rec.RotatedAt = now
	if rec.RotatedFrom == "" {
		rec.RotatedFrom = rec.ID
	}
	if err := s.writeMeta(rec); err != nil {
		return domain.McpRemotePublicationCreated{}, err
	}

	return domain.McpRemotePublicationCreated{
		Publication: s.toViewLocked(rec, now),
		Bearer:      bearer,
	}, nil
}

// Revoke removes one publication.
func (s *Store) Revoke(publicationID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byID[publicationID]
	if !ok {
		return false
	}
	delete(s.byID, publicationID)
	if s.byGrant[rec.GrantID] == publicationID {
		delete(s.byGrant, rec.GrantID)
	}
	s.removeMeta(publicationID)
	return true
}

// RevokeForGrant removes publications bound to grantID.
func (s *Store) RevokeForGrant(grantID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, rec := range s.byID {
		if rec.GrantID != grantID {
			continue
		}
		delete(s.byID, id)
		s.removeMeta(id)
		n++
	}
	delete(s.byGrant, grantID)
	return n
}

// RevokeForGrants removes any publication whose grant id is in ids.
func (s *Store) RevokeForGrants(ids map[string]struct{}) int {
	if len(ids) == 0 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, rec := range s.byID {
		if _, ok := ids[rec.GrantID]; !ok {
			continue
		}
		delete(s.byID, id)
		delete(s.byGrant, rec.GrantID)
		s.removeMeta(id)
		n++
	}
	return n
}

// RevokeAll clears every publication.
func (s *Store) RevokeAll() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.byID)
	for id := range s.byID {
		s.removeMeta(id)
	}
	s.byID = make(map[string]*Record)
	s.byGrant = make(map[string]string)
	return n
}

// Close clears in-memory state and metadata files.
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.byID {
		s.removeMeta(id)
	}
	s.byID = make(map[string]*Record)
	s.byGrant = make(map[string]string)
}

// List returns active publications (no secrets).
func (s *Store) List() []domain.McpRemotePublication {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	out := make([]domain.McpRemotePublication, 0, len(s.byID))
	for _, rec := range s.byID {
		if !rec.alive(now) {
			continue
		}
		out = append(out, s.toViewLocked(rec, now))
	}
	return out
}

// Get returns one publication view.
func (s *Store) Get(publicationID string) (domain.McpRemotePublication, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.byID[publicationID]
	if !ok || !rec.alive(time.Now().UTC()) {
		return domain.McpRemotePublication{}, false
	}
	return s.toViewLocked(rec, time.Now().UTC()), true
}

// MatchesBearer reports whether secret belongs to an active remote publication (bridge guard).
func (s *Store) MatchesBearer(secret []byte) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	for _, rec := range s.byID {
		if !rec.alive(now) {
			continue
		}
		want := hashSecret(rec.Salt, secret)
		if subtle.ConstantTimeCompare(want, rec.SecretHash) == 1 {
			return true
		}
	}
	return false
}

// Authorize resolves a remote bearer to a publication id and grant id.
func (s *Store) Authorize(secret []byte) (publicationID, grantID string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for _, rec := range s.byID {
		if !rec.alive(now) {
			continue
		}
		want := hashSecret(rec.Salt, secret)
		if subtle.ConstantTimeCompare(want, rec.SecretHash) != 1 {
			continue
		}
		rec.LastAccess = now
		return rec.ID, rec.GrantID, nil
	}
	return "", "", fmt.Errorf("publication not found")
}

func (s *Store) toViewLocked(rec *Record, now time.Time) domain.McpRemotePublication {
	remaining := int64(rec.ExpiresAt.Sub(now).Seconds())
	if remaining < 0 {
		remaining = 0
	}
	var rotated *time.Time
	if !rec.RotatedAt.IsZero() {
		t := rec.RotatedAt
		rotated = &t
	}
	var last *time.Time
	if !rec.LastAccess.IsZero() {
		t := rec.LastAccess
		last = &t
	}
	return domain.McpRemotePublication{
		ID:              rec.ID,
		GrantID:         rec.GrantID,
		CreatedAt:       rec.CreatedAt,
		ExpiresAt:       rec.ExpiresAt,
		RemainingTTLSec: remaining,
		RotatedAt:       rotated,
		LastAccessAt:    last,
	}
}