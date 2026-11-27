package cluster

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/kube"
)

// AdoptInput wires an already-built client into a live session without dialing
// the API server. It exists for tests and for MCP integration tests that need
// a connected manager without network.
type AdoptInput struct {
	ClusterID       string
	ServerVersion   string
	Namespace       string
	Client          *kube.ClusterClient
	Catalogue       []domain.KindInfo
	Discovery       domain.DiscoverySnapshot
	APIResources    []kube.APIResource
	Namespaces      []string
}

// AdoptConnectedSession registers a connected session using the supplied client.
func (m *Manager) AdoptConnectedSession(in AdoptInput) (domain.Session, error) {
	if in.Client == nil {
		return domain.Session{}, fmt.Errorf("a cluster client is required")
	}
	cluster, err := m.repo.Get(in.ClusterID)
	if err != nil {
		return domain.Session{}, err
	}

	catalogue := in.Catalogue
	if len(catalogue) == 0 {
		catalogue = domain.Catalogue()
	}
	kinds := make(map[domain.Kind]domain.KindInfo, len(catalogue))
	for _, info := range catalogue {
		kinds[info.Kind] = info
	}

	sessionEpoch := uuid.NewString()
	discovery := in.Discovery
	if discovery.ClusterID == "" {
		discovery = domain.DiscoverySnapshot{
			ClusterID:    in.ClusterID,
			SessionEpoch: sessionEpoch,
			ObservedAt:   time.Now().UTC(),
			Complete:     true,
		}
	}

	namespace := in.Namespace
	if namespace == "" {
		namespace = m.repo.Namespace(in.ClusterID)
	}
	if namespace == "" {
		namespace = defaultNamespace(in.Namespaces)
	}

	serverVersion := in.ServerVersion
	if serverVersion == "" {
		serverVersion = in.Client.ServerVersion
	}

	hub := kube.NewWatchHub(in.Client.StreamDynamic, func(change kube.Change) {
		m.notifyResources(in.ClusterID, change)
	}, func(_ schema.GroupVersionResource, _ error) {
		m.SuspendForAuthFailure(in.ClusterID)
	})

	now := time.Now()

	m.mu.Lock()
	if previous, ok := m.sessions[in.ClusterID]; ok && previous.hub != nil {
		previous.hub.Close()
	}
	m.sessions[in.ClusterID] = &session{
		cluster:       cluster,
		state:         domain.ClusterConnected,
		namespace:     namespace,
		client:        in.Client,
		hub:           hub,
		serverVersion: serverVersion,
		connectedAt:   &now,
		namespaces:    in.Namespaces,
		resources:     in.APIResources,
		sessionEpoch:  sessionEpoch,
		discovery:     discovery,
		catalogue:     catalogue,
		kinds:         kinds,
	}
	view := m.sessionView(in.ClusterID)
	m.mu.Unlock()

	m.emit(EventSessionChanged, view)
	return view, nil
}