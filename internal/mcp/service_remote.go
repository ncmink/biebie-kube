package mcp

import (
	"fmt"
	"time"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/grant"
	"biebie-kube/internal/mcp/remote"
)

// RemotePublications exposes the remote bearer store (may be nil).
func (s *Service) RemotePublications() *remote.Store { return s.remote }

// EnableRemotePublication mints a transport-bound bearer for an active grant.
func (s *Service) EnableRemotePublication(in domain.McpRemotePublicationInput) (domain.McpRemotePublicationCreated, error) {
	if !s.Enabled() {
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("MCP is disabled")
	}
	if s.remote == nil {
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("remote publications are unavailable")
	}
	rec, ok := s.grants.RecordByID(in.GrantID)
	if !ok {
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("grant not found")
	}
	if s.clusters != nil && s.clusters.SessionEpoch(rec.ClusterID) != rec.SessionEpoch {
		s.RevokeGrant(in.GrantID)
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("cluster session changed")
	}
	ttl := time.Duration(in.LifetimeMin) * time.Minute
	if in.LifetimeMin <= 0 {
		ttl = time.Duration(domain.DefaultRemoteBearerLifetimeMin) * time.Minute
	}
	if in.LifetimeMin > domain.MaxRemoteBearerLifetimeMin {
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("remote lifetime exceeds maximum")
	}
	out, err := s.remote.Create(in.GrantID, rec.ExpiresAt, ttl)
	if err != nil {
		return domain.McpRemotePublicationCreated{}, err
	}
	out.Publication.ClientLabel = rec.ClientLabel
	out.Publication.ClusterID = rec.ClusterID
	return out, nil
}

// RotateRemotePublication replaces the bearer secret for a publication.
func (s *Service) RotateRemotePublication(publicationID string) (domain.McpRemotePublicationCreated, error) {
	if s.remote == nil {
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("remote publications are unavailable")
	}
	existing, ok := s.remote.Get(publicationID)
	if !ok {
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("publication not found")
	}
	rec, ok := s.grants.RecordByID(existing.GrantID)
	if !ok {
		s.remote.Revoke(publicationID)
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("grant not found")
	}
	if s.clusters != nil && s.clusters.SessionEpoch(rec.ClusterID) != rec.SessionEpoch {
		s.RevokeGrant(existing.GrantID)
		return domain.McpRemotePublicationCreated{}, fmt.Errorf("cluster session changed")
	}
	out, err := s.remote.Rotate(publicationID)
	if err != nil {
		return domain.McpRemotePublicationCreated{}, err
	}
	out.Publication.ClientLabel = rec.ClientLabel
	out.Publication.ClusterID = rec.ClusterID
	return out, nil
}

// RevokeRemotePublication ends one remote bearer; the grant may stay active for stdio.
func (s *Service) RevokeRemotePublication(publicationID string) bool {
	if s.remote == nil {
		return false
	}
	return s.remote.Revoke(publicationID)
}

// ListRemotePublications returns active publications without secrets.
func (s *Service) ListRemotePublications() []domain.McpRemotePublication {
	if s.remote == nil {
		return nil
	}
	list := s.remote.List()
	for i := range list {
		if rec, ok := s.grants.RecordByID(list[i].GrantID); ok {
			list[i].ClientLabel = rec.ClientLabel
			list[i].ClusterID = rec.ClusterID
		}
	}
	return list
}

// AuthorizeRemote resolves a remote bearer to the bound grant record (HTTP transport, P2-7b).
func (s *Service) AuthorizeRemote(secret []byte) (*grant.Record, string, error) {
	if s.remote == nil || s.grants == nil {
		return nil, "", fmt.Errorf("remote publications are unavailable")
	}
	pubID, grantID, err := s.remote.Authorize(secret)
	if err != nil {
		return nil, "", err
	}
	rec, ok := s.grants.RecordByID(grantID)
	if !ok {
		s.remote.Revoke(pubID)
		return nil, "", fmt.Errorf("grant not found")
	}
	s.grants.TouchAccess(grantID, time.Now().UTC())
	return rec, pubID, nil
}

// RevokeCluster revokes grants and cascades remote publications.
func (s *Service) RevokeCluster(clusterID, epoch string) {
	if s.grants == nil {
		return
	}
	ids := s.grants.RevokeCluster(clusterID, epoch)
	if s.remote == nil || len(ids) == 0 {
		return
	}
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	s.remote.RevokeForGrants(set)
}

// ShutdownGrants removes all grants and remote publications (desktop exit).
func (s *Service) ShutdownGrants() {
	s.StopRemoteHTTP()
	if s.grants != nil {
		s.grants.Close()
	}
	if s.remote != nil {
		s.remote.Close()
	}
}