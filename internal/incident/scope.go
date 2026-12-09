package incident

import (
	"errors"

	"biebie-kube/internal/domain"
)

// Scope limits what Explain may read for MCP and other exporters.
type Scope struct {
	// NamespaceScoped when true blocks cluster-wide collectors such as Overview.
	NamespaceScoped bool
	// Grant, when set, restricts every evidence source to what an export grant
	// authorizes. A nil Grant is the desktop's own unrestricted view.
	Grant *GrantScope
}

// GrantScope is the authorization an exporter hands to Explain. Each source is
// checked before it is queried; permission to read the root object implies
// nothing about related objects.
type GrantScope struct {
	// AllowKind reports whether objects of a kind may be read, for owners and
	// children alike. It must apply the exporter's full kind authorization.
	AllowKind func(domain.Kind) bool
	// Events authorizes reading Kubernetes Events about authorized objects.
	Events bool
	// CertHealth authorizes CSR and imported kubelet certificate evidence.
	CertHealth bool
	// NodeCapacity authorizes the cluster-wide scheduler accounting behind
	// get_node_capacity: allocatable, requests and limits, never live usage.
	NodeCapacity bool
	// AllNamespaces authorizes reads that span namespaces, such as the pods
	// scheduled on a node.
	AllNamespaces bool
	// Metrics authorizes metrics.k8s.io reads for authorized pods (Explain
	// sample and get_resource_metrics). It does not imply cluster-wide usage.
	Metrics bool
	// Alive is checked between collection steps so a grant revoked or a
	// session replaced mid-investigation stops further reads.
	Alive func() bool
}

// ErrGrantNoLongerValid aborts an investigation whose grant ended mid-flight.
var ErrGrantNoLongerValid = errors.New("grant is no longer valid")

// Evidence source labels shared by coverage and exporters.
const (
	SourcePodState         = "Pod state"
	SourceNodeState        = "Node state"
	SourceWorkloadStatus   = "Workload status"
	SourceRelatedPods      = "Related pods"
	SourceOwners           = "Controller owners"
	SourceReplicaSets      = "ReplicaSets"
	SourceEvents           = "Events"
	SourcePodsOnNode       = "Pods on node"
	SourcePodEvents        = "Pod events"
	SourceNodeCapacity     = "Node capacity"
	SourceCertificateState = "Certificate health"
	SourcePodMetrics       = "Pod metrics"
)

func (s Scope) restricted() bool { return s.Grant != nil }

func (s Scope) allowKind(kind domain.Kind) bool {
	if s.Grant == nil {
		return true
	}
	return s.Grant.AllowKind != nil && s.Grant.AllowKind(kind)
}

func (s Scope) allowEvents() bool { return s.Grant == nil || s.Grant.Events }

func (s Scope) allowCertHealth() bool { return s.Grant == nil || s.Grant.CertHealth }

func (s Scope) allowNodeCapacity() bool { return s.Grant == nil || s.Grant.NodeCapacity }

func (s Scope) allowMetrics() bool { return s.Grant == nil || s.Grant.Metrics }

// allowPodsAcrossNamespaces gates reads like pods-on-node, whose results and
// aggregate counts span namespaces the grant may not cover.
func (s Scope) allowPodsAcrossNamespaces() bool {
	if s.Grant == nil {
		return true
	}
	return s.Grant.AllNamespaces && s.allowKind(domain.KindPod)
}

func (s Scope) alive() bool {
	if s.Grant == nil || s.Grant.Alive == nil {
		return true
	}
	return s.Grant.Alive()
}
