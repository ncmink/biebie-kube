package domain

import "time"

// CertStatus is the expiry verdict for one certificate. The zero value is
// unknown so that a record nobody evaluated can never read as healthy.
type CertStatus string

const (
	CertStatusUnknown  CertStatus = "unknown"
	CertStatusHealthy  CertStatus = "healthy"
	CertStatusWarning  CertStatus = "warning"
	CertStatusCritical CertStatus = "critical"
	CertStatusExpired  CertStatus = "expired"
)

// CertType distinguishes kubelet client from serving certificates, and the
// API endpoint a client reaches from the API server certificate behind it.
type CertType string

const (
	CertTypeKubeadmControlPlane CertType = "kubeadm_control_plane"
	CertTypeKubeadmCA           CertType = "kubeadm_ca"
	CertTypeRancherComponent    CertType = "rancher_component"
	CertTypeRancherCA           CertType = "rancher_ca"
	CertTypeKubeletClient       CertType = "kubelet_client"
	CertTypeKubeletServing      CertType = "kubelet_serving"
	// CertTypeAPIEndpointTLS is the certificate presented at the kubeconfig
	// server URL. It is the API server's own certificate only when nothing
	// terminates TLS in front of it; see CertRecord.EndpointKind.
	CertTypeAPIEndpointTLS  CertType = "api_endpoint_tls"
	CertTypeClusterCAPublic CertType = "cluster_ca_public"
	CertTypeCABundle        CertType = "ca_bundle"
	CertTypeOpenSSLLeaf     CertType = "openssl_leaf"
)

// CertSource reports how the record was obtained.
type CertSource string

const (
	CertSourceAPI      CertSource = "api"
	CertSourceImported CertSource = "imported"
	CertSourceObserved CertSource = "observed"
	CertSourceEvent    CertSource = "event"
	CertSourceMetrics  CertSource = "metrics"
)

// Freshness says whether a record still describes the cluster as it is now.
type Freshness string

const (
	FreshnessFresh   Freshness = "fresh"
	FreshnessStale   Freshness = "stale"
	FreshnessUnknown Freshness = "unknown"
)

// EndpointKind classifies the TLS endpoint a kubeconfig points at.
type EndpointKind string

const (
	EndpointAPIServer EndpointKind = "apiserver"
	// EndpointProxy is a load balancer, Rancher proxy or other TLS terminator:
	// its certificate says nothing about the API server certificates behind it.
	EndpointProxy   EndpointKind = "proxy"
	EndpointUnknown EndpointKind = "unknown"
)

// NodeAccessState explains missing or stale node-level inspection.
type NodeAccessState string

const (
	NodeAccessNotConfigured NodeAccessState = "not_configured"
	NodeAccessImported      NodeAccessState = "imported"
	NodeAccessStaleImport   NodeAccessState = "stale_import"
	NodeAccessAPIOnly       NodeAccessState = "api_only"
)

// NodeCoverage is whether one node's certificates have current evidence.
type NodeCoverage string

const (
	NodeCoverageChecked       NodeCoverage = "checked"
	NodeCoverageStale         NodeCoverage = "stale"
	NodeCoverageUnchecked     NodeCoverage = "unchecked"
	NodeCoverageNotApplicable NodeCoverage = "not_applicable"
)

// RotationState is rotation health for one node. It is deliberately separate
// from expiry: a certificate can be far from expiry while rotation is broken,
// and the absence of pending CSRs is never evidence that rotation works.
type RotationState string

const (
	RotationOK         RotationState = "ok"
	RotationInProgress RotationState = "in_progress"
	RotationStalled    RotationState = "stalled"
	RotationFailing    RotationState = "failing"
	// RotationDue is RKE2/k3s: inside the renewal window, renewed on the next
	// service restart.
	RotationDue           RotationState = "due"
	RotationNotDue        RotationState = "not_due"
	RotationUnknown       RotationState = "unknown"
	RotationNotApplicable RotationState = "not_applicable"
)

// DimensionState is the cluster-level verdict for one health dimension.
type DimensionState string

const (
	DimensionHealthy       DimensionState = "healthy"
	DimensionWarning       DimensionState = "warning"
	DimensionCritical      DimensionState = "critical"
	DimensionExpired       DimensionState = "expired"
	DimensionIncomplete    DimensionState = "incomplete"
	DimensionUnknown       DimensionState = "unknown"
	DimensionNotApplicable DimensionState = "not_applicable"
)

// CheckState is the outcome of one provider-specific check.
type CheckState string

const (
	CheckOK            CheckState = "ok"
	CheckWarning       CheckState = "warning"
	CheckCritical      CheckState = "critical"
	CheckUnknown       CheckState = "unknown"
	CheckError         CheckState = "error"
	CheckNotApplicable CheckState = "not_applicable"
	CheckNotConfigured CheckState = "not_configured"
	// CheckProviderManaged marks certificates the cloud provider owns; they are
	// not verified by Biebie Kube and must not count as healthy.
	CheckProviderManaged CheckState = "provider_managed"
)

// CertThresholds configure warning bands (days remaining).
type CertThresholds struct {
	WarningDays  int `json:"warningDays"`
	CriticalDays int `json:"criticalDays"`
}

// DefaultCertThresholds matches the product spec.
func DefaultCertThresholds() CertThresholds {
	return CertThresholds{WarningDays: 30, CriticalDays: 7}
}

// CertFileHealth describes PEM path metadata without reading private keys.
type CertFileHealth struct {
	PathPresent      bool   `json:"pathPresent"`
	SymlinkTarget    string `json:"symlinkTarget,omitempty"`
	SymlinkResolves  bool   `json:"symlinkResolves"`
	PairedKeyPresent bool   `json:"pairedKeyPresent"`
}

// CertChainEntry is one issuer above a leaf in the same file or handshake.
type CertChainEntry struct {
	Subject       string     `json:"subject"`
	NotAfter      *time.Time `json:"notAfter,omitempty"`
	DaysRemaining *int       `json:"daysRemaining,omitempty"`
	Status        CertStatus `json:"status"`
}

// CertRecord is one certificate row in the health view.
type CertRecord struct {
	ClusterID         string     `json:"clusterId"`
	Node              string     `json:"node,omitempty"`
	NodeRole          string     `json:"nodeRole,omitempty"`
	Type              CertType   `json:"type"`
	Name              string     `json:"name"`
	Subject           string     `json:"subject,omitempty"`
	Issuer            string     `json:"issuer,omitempty"`
	DNSNames          []string   `json:"dnsNames,omitempty"`
	NotBefore         *time.Time `json:"notBefore,omitempty"`
	NotAfter          *time.Time `json:"notAfter,omitempty"`
	DaysRemaining     *int       `json:"daysRemaining,omitempty"`
	Status            CertStatus `json:"status"`
	ExternallyManaged *bool      `json:"externallyManaged,omitempty"`
	Source            CertSource `json:"source"`
	// Provenance says in words where the data came from, e.g. "TLS handshake
	// verified against kubeconfig certificate-authority-data".
	Provenance string `json:"provenance"`
	// CollectedAt is when the evidence was observed: the handshake time, the
	// paste time, the event's last timestamp or the metric sample time.
	CollectedAt time.Time        `json:"collectedAt"`
	Freshness   Freshness        `json:"freshness"`
	Verified    bool             `json:"verified"`
	Chain       []CertChainEntry `json:"chain,omitempty"`
	// EndpointKind is set only on API endpoint records.
	EndpointKind EndpointKind    `json:"endpointKind,omitempty"`
	FileHealth   *CertFileHealth `json:"fileHealth,omitempty"`
	Reason       string          `json:"reason,omitempty"`
}

// RotationConfig holds kubelet rotation flags when known.
type RotationConfig struct {
	RotateCertificates *bool  `json:"rotateCertificates,omitempty"`
	ServerTLSBootstrap *bool  `json:"serverTLSBootstrap,omitempty"`
	Source             string `json:"source,omitempty"`
}

// CSRRecord is a safe summary of one CertificateSigningRequest.
type CSRRecord struct {
	Name            string    `json:"name"`
	SignerName      string    `json:"signerName"`
	Requestor       string    `json:"requestor"`
	Groups          []string  `json:"groups,omitempty"`
	State           string    `json:"state"`
	CreatedAt       time.Time `json:"createdAt"`
	Age             string    `json:"age"`
	Usages          []string  `json:"usages,omitempty"`
	NodeName        string    `json:"nodeName,omitempty"`
	ConditionReason string    `json:"conditionReason,omitempty"`
}

// RotationBinding reports kubeadm auto-approve wiring.
type RotationBinding struct {
	ClusterRole        string   `json:"clusterRole"`
	ClusterRoleBinding string   `json:"clusterRoleBinding"`
	Subjects           []string `json:"subjects,omitempty"`
	Present            bool     `json:"present"`
	Misconfigured      bool     `json:"misconfigured"`
	Detail             string   `json:"detail,omitempty"`
	Skipped            bool     `json:"skipped,omitempty"`
	SkipReason         string   `json:"skipReason,omitempty"`
}

// NodeRotation is rotation health for one node with the evidence behind it.
type NodeRotation struct {
	State  RotationState `json:"state"`
	Reason string        `json:"reason"`
	Source CertSource    `json:"source,omitempty"`
}

// NodeCertSummary rolls up one node's certificate state. Each part is kept
// apart so a reader can see which one is missing rather than a single verdict.
type NodeCertSummary struct {
	NodeName string `json:"nodeName"`
	// DisplayName is the shortest name that is still unique in the cluster.
	DisplayName    string          `json:"displayName"`
	Role           string          `json:"role"`
	KubeletVersion string          `json:"kubeletVersion,omitempty"`
	AccessState    NodeAccessState `json:"accessState"`
	Coverage       NodeCoverage    `json:"coverage"`
	CoverageReason string          `json:"coverageReason,omitempty"`
	KubeletClient  *CertRecord     `json:"kubeletClient,omitempty"`
	// ControlPlane is coverage of the node's control plane certificates; it is
	// not_applicable on workers and on provider-managed control planes.
	ControlPlane       NodeCoverage    `json:"controlPlane"`
	ControlPlaneSource CertSource      `json:"controlPlaneSource,omitempty"`
	ControlPlaneAt     *time.Time      `json:"controlPlaneAt,omitempty"`
	Rotation           NodeRotation    `json:"rotation"`
	RotationConfig     *RotationConfig `json:"rotationConfig,omitempty"`
	// Advisory carries lifecycle guidance such as RKE2 renew-on-restart.
	Advisory string `json:"advisory,omitempty"`
}

// CertCheck is one provider-specific check with its own state. Checks that do
// not apply to the detected provider are reported as not_applicable so the
// dashboard stays the same shape across providers.
type CertCheck struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Dimension  string     `json:"dimension"`
	State      CheckState `json:"state"`
	Detail     string     `json:"detail"`
	Source     CertSource `json:"source,omitempty"`
	ObservedAt *time.Time `json:"observedAt,omitempty"`
	Action     string     `json:"action,omitempty"`
}

// CertDimension is the verdict for one of expiry, rotation, coverage or freshness.
type CertDimension struct {
	State   DimensionState `json:"state"`
	Summary string         `json:"summary"`
}

// CertDimensions keeps the four health dimensions apart.
type CertDimensions struct {
	Expiry    CertDimension `json:"expiry"`
	Rotation  CertDimension `json:"rotation"`
	Coverage  CertDimension `json:"coverage"`
	Freshness CertDimension `json:"freshness"`
}

// CertCoverageCounts tallies node coverage.
type CertCoverageCounts struct {
	Total         int `json:"total"`
	Checked       int `json:"checked"`
	Stale         int `json:"stale"`
	Unchecked     int `json:"unchecked"`
	NotApplicable int `json:"notApplicable"`
}

// CertImportKind selects which parser runs on pasted text.
type CertImportKind string

const (
	CertImportAuto              CertImportKind = "auto"
	CertImportKubeadmExpiration CertImportKind = "kubeadm_expiration"
	// Output of `rke2 certificate check` or `k3s certificate check`, in either
	// the log or the --output table format.
	CertImportRancherCertificateCheck CertImportKind = "rancher_certificate_check"
	CertImportKubeletClientOpenSSL    CertImportKind = "kubelet_client_openssl"
	CertImportKubeletConfigSnippet    CertImportKind = "kubelet_config_snippet"
	CertImportKubeletPKILs            CertImportKind = "kubelet_pki_ls"
)

// CertImportRequest is pasted or file-backed node inspection data.
type CertImportRequest struct {
	NodeName string         `json:"nodeName"`
	Kind     CertImportKind `json:"kind"`
	Text     string         `json:"text"`
}

// CertImportResult reports parse outcome.
type CertImportResult struct {
	RecordsAdded int             `json:"recordsAdded"`
	NodeName     string          `json:"nodeName,omitempty"`
	Kind         CertImportKind  `json:"kind,omitempty"`
	AccessState  NodeAccessState `json:"accessState"`
	// NodeRequired is true when the paste carries no hostname and the
	// operator must say which node it came from.
	NodeRequired bool            `json:"nodeRequired,omitempty"`
	Issues       []IncidentIssue `json:"issues,omitempty"`
}

// KubeDistribution is the Kubernetes distribution inferred from node metadata.
type KubeDistribution string

const (
	KubeDistributionUnknown KubeDistribution = "unknown"
	KubeDistributionKubeadm KubeDistribution = "kubeadm"
	KubeDistributionRKE2    KubeDistribution = "rke2"
	KubeDistributionK3s     KubeDistribution = "k3s"
	KubeDistributionEKS     KubeDistribution = "eks"
	KubeDistributionGKE     KubeDistribution = "gke"
	KubeDistributionAKS     KubeDistribution = "aks"
)

// CertProvider describes how the distribution was decided.
type CertProvider struct {
	Distribution KubeDistribution `json:"distribution"`
	Detected     KubeDistribution `json:"detected"`
	// Overridden is true when the operator chose the distribution by hand.
	Overridden          bool     `json:"overridden"`
	Signals             []string `json:"signals,omitempty"`
	ManagedControlPlane bool     `json:"managedControlPlane"`
	// RenewalWindowDays is RKE2/k3s renew-on-start; zero elsewhere.
	RenewalWindowDays int    `json:"renewalWindowDays,omitempty"`
	RenewalWindowNote string `json:"renewalWindowNote,omitempty"`
}

// PrometheusRef names an in-cluster Prometheus reached through the API
// server's service proxy, so no extra network path is needed.
type PrometheusRef struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	Port      string `json:"port"`
	Scheme    string `json:"scheme,omitempty"`
}

// CertHealthSettings are the per-cluster choices the operator can make.
type CertHealthSettings struct {
	ProviderOverride KubeDistribution `json:"providerOverride,omitempty"`
	Prometheus       *PrometheusRef   `json:"prometheus,omitempty"`
}

// CertCommand is one copy-paste command the operator runs on a node.
type CertCommand struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Scope   string `json:"scope"`
	Command string `json:"command"`
	Note    string `json:"note,omitempty"`
}

// CertHealthReport is the cluster certificate health payload.
type CertHealthReport struct {
	ClusterID    string         `json:"clusterId"`
	SessionEpoch string         `json:"sessionEpoch"`
	CollectedAt  time.Time      `json:"collectedAt"`
	Thresholds   CertThresholds `json:"thresholds"`
	// Overall combines the dimensions: problems first, then incomplete
	// coverage or stale data, and healthy only when every part is verified.
	Overall    DimensionState `json:"overall"`
	Dimensions CertDimensions `json:"dimensions"`
	// WorstStatus is the worst expiry status among records that were checked.
	WorstStatus  CertStatus         `json:"worstStatus"`
	NodeCoverage CertCoverageCounts `json:"nodeCoverage"`
	Records      []CertRecord       `json:"records"`
	CSRs         []CSRRecord        `json:"csrs"`
	Bindings     []RotationBinding  `json:"bindings"`
	Nodes        []NodeCertSummary  `json:"nodes"`
	Checks       []CertCheck        `json:"checks"`
	Findings     []IncidentFinding  `json:"findings"`
	Coverage     IncidentCoverage   `json:"coverage"`
	Issues       []IncidentIssue    `json:"issues,omitempty"`
	Provider     CertProvider       `json:"provider"`
	Settings     CertHealthSettings `json:"settings"`
	// ImportFreshnessDays is the age after which pasted data stops counting.
	ImportFreshnessDays int  `json:"importFreshnessDays"`
	KubeadmCluster      bool `json:"kubeadmCluster"`
	// Distribution and ManagedControlPlane mirror Provider for older callers.
	Distribution        KubeDistribution `json:"distribution"`
	ManagedControlPlane bool             `json:"managedControlPlane"`
	Commands            []CertCommand    `json:"commands"`
}
