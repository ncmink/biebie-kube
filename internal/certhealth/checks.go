package certhealth

import (
	"fmt"
	"strings"
	"time"

	"biebie-kube/internal/domain"
)

// evidence is everything one collection pass saw, before it is judged.
type evidence struct {
	provider domain.CertProvider
	kubeadm  bool
	now      time.Time

	endpoint      *domain.CertRecord
	endpointIssue *domain.IncidentIssue

	caRecords []domain.CertRecord
	caIssue   *domain.IncidentIssue

	kubeletConfig domain.CertCheck

	bindings     []domain.RotationBinding
	bindingIssue *domain.IncidentIssue

	csrs     []domain.CSRRecord
	csrIssue *domain.IncidentIssue

	events      []NodeExpirationEvent
	eventsIssue *domain.IncidentIssue

	metricsConfigured bool
	metrics           map[string]*NodeMetrics
	metricsErr        error

	nodes   []domain.NodeCertSummary
	records []domain.CertRecord
}

func (e *evidence) observed() *time.Time {
	t := e.now
	return &t
}

func checkFromStatus(s domain.CertStatus) domain.CheckState {
	switch s {
	case domain.CertStatusHealthy:
		return domain.CheckOK
	case domain.CertStatusWarning:
		return domain.CheckWarning
	case domain.CertStatusCritical, domain.CertStatusExpired:
		return domain.CheckCritical
	}
	return domain.CheckUnknown
}

// BuildChecks returns the same list of checks for every provider; the ones
// that do not apply say so instead of disappearing.
func buildChecks(e *evidence) []domain.CertCheck {
	return []domain.CertCheck{
		endpointCheck(e),
		apiServerCheck(e),
		controlPlaneCheck(e),
		caCheck(e),
		e.kubeletConfig,
		approvalRBACCheck(e),
		csrRotationCheck(e),
		expirationEventsCheck(e),
		metricsCheck(e),
	}
}

func endpointCheck(e *evidence) domain.CertCheck {
	c := domain.CertCheck{ID: "api-endpoint-tls", Title: "API endpoint TLS (kubeconfig server)", Dimension: "expiry", Source: domain.CertSourceObserved, ObservedAt: e.observed()}
	if e.endpointIssue != nil {
		c.State = domain.CheckError
		c.Detail = e.endpointIssue.Message
		c.Action = endpointAction(e.endpointIssue.Code)
		return c
	}
	if e.endpoint == nil {
		c.State = domain.CheckUnknown
		c.Detail = "The endpoint was not inspected."
		return c
	}
	c.State = checkFromStatus(e.endpoint.Status)
	kind := "the API server itself"
	if e.endpoint.EndpointKind == domain.EndpointProxy {
		kind = "a load balancer or proxy in front of the API server"
	} else if e.endpoint.EndpointKind == domain.EndpointUnknown {
		kind = "an endpoint that could not be identified as the API server"
	}
	c.Detail = fmt.Sprintf("Verified certificate for %s, served by %s; %s.", e.endpoint.Name, kind, expiryPhrase(e.endpoint))
	return c
}

func endpointAction(code string) string {
	switch code {
	case "unknown_authority":
		return "Set certificate-authority-data in the kubeconfig to the CA that issued the presented certificate (shown above). If a load balancer terminates TLS, use its CA."
	case "hostname_mismatch":
		return "Point the kubeconfig server at a name the certificate covers, or set tls-server-name to one of its names. Add the address to the API server certificate SANs if you own it."
	case "expired":
		return "Renew the certificate on whichever component serves this endpoint (API server, load balancer or proxy)."
	case "ca_file_unreadable", "ca_invalid":
		return "Fix the certificate-authority setting in the kubeconfig."
	case "unreachable":
		return "Check network access to the API endpoint (VPN, tunnel, firewall)."
	}
	return ""
}

func expiryPhrase(r *domain.CertRecord) string {
	if r.NotAfter == nil {
		return "expiry unknown"
	}
	if r.DaysRemaining == nil {
		return "expires " + r.NotAfter.Format("2006-01-02")
	}
	if *r.DaysRemaining < 0 {
		return "expired " + r.NotAfter.Format("2006-01-02")
	}
	return fmt.Sprintf("expires %s (%d days)", r.NotAfter.Format("2006-01-02"), *r.DaysRemaining)
}

func apiServerCheck(e *evidence) domain.CertCheck {
	c := domain.CertCheck{ID: "apiserver-serving", Title: "API server serving certificate", Dimension: "expiry"}
	switch {
	case e.provider.ManagedControlPlane:
		c.State = domain.CheckProviderManaged
		c.Detail = fmt.Sprintf("%s manages the API server certificate. It is not directly verified; the endpoint check above shows what clients see.", distributionLabel(e.provider.Distribution))
	case e.endpoint != nil && e.endpoint.Verified && e.endpoint.EndpointKind == domain.EndpointAPIServer:
		c.State = checkFromStatus(e.endpoint.Status)
		c.Source = domain.CertSourceObserved
		c.ObservedAt = e.observed()
		c.Detail = "The kubeconfig server is the API server, so the endpoint certificate is the API server certificate: " + expiryPhrase(e.endpoint) + "."
	default:
		c.State = domain.CheckUnknown
		c.Detail = "The kubeconfig points at a load balancer or proxy, or the endpoint could not be verified, so the API server certificate behind it is not visible from the API."
		c.Action = controlPlaneCommand(e.provider)
		if recs := controlPlaneRecords(e.records); len(recs) > 0 {
			c.State = checkFromStatus(RollupStatus(recs))
			c.Source = domain.CertSourceImported
			c.Detail = "Taken from pasted control plane certificate output."
		}
	}
	return c
}

func controlPlaneCommand(p domain.CertProvider) string {
	for _, cmd := range CommandsForDistribution(p.Distribution) {
		if strings.Contains(cmd.Scope, "control-plane") || cmd.ID == "rke2-check" || cmd.ID == "k3s-check" {
			return "Run on a control-plane node and paste the output: " + cmd.Command
		}
	}
	return ""
}

func controlPlaneRecords(records []domain.CertRecord) []domain.CertRecord {
	var out []domain.CertRecord
	for _, r := range currentRecords(records) {
		switch r.Type {
		case domain.CertTypeKubeadmControlPlane, domain.CertTypeKubeadmCA, domain.CertTypeRancherComponent, domain.CertTypeRancherCA:
			out = append(out, r)
		}
	}
	return out
}

func controlPlaneCheck(e *evidence) domain.CertCheck {
	c := domain.CertCheck{ID: "control-plane-certs", Title: "Control plane certificates", Dimension: "coverage"}
	if e.provider.ManagedControlPlane {
		c.State = domain.CheckProviderManaged
		c.Detail = fmt.Sprintf("The control plane is run by %s; its certificates are rotated by the provider and are not directly verified.", distributionLabel(e.provider.Distribution))
		return c
	}
	total, checked := 0, 0
	for _, n := range e.nodes {
		if n.ControlPlane == domain.NodeCoverageNotApplicable {
			continue
		}
		total++
		if n.ControlPlane == domain.NodeCoverageChecked {
			checked++
		}
	}
	if total == 0 {
		c.State = domain.CheckUnknown
		c.Detail = "No control-plane node was found in the node list."
		return c
	}
	recs := controlPlaneRecords(e.records)
	c.Source = domain.CertSourceImported
	c.Detail = fmt.Sprintf("Checked on %d of %d control-plane node(s).", checked, total)
	switch {
	case checked == 0:
		c.State = domain.CheckUnknown
		c.Action = controlPlaneCommand(e.provider)
	default:
		c.State = checkFromStatus(RollupStatus(recs))
		if checked < total && c.State == domain.CheckOK {
			c.State = domain.CheckUnknown
		}
	}
	return c
}

func caCheck(e *evidence) domain.CertCheck {
	c := domain.CertCheck{ID: "ca-bundles", Title: "Cluster CA bundles", Dimension: "expiry", Source: domain.CertSourceAPI, ObservedAt: e.observed()}
	if e.caIssue != nil {
		c.State = domain.CheckError
		c.Detail = e.caIssue.Message
		return c
	}
	if len(e.caRecords) == 0 {
		c.State = domain.CheckUnknown
		c.Detail = "No CA bundle was readable (kube-root-ca.crt, extension-apiserver-authentication)."
		return c
	}
	c.State = checkFromStatus(RollupStatus(e.caRecords))
	c.Detail = fmt.Sprintf("%d CA certificate(s) published in ConfigMaps.", len(e.caRecords))
	return c
}

func approvalRBACCheck(e *evidence) domain.CertCheck {
	c := domain.CertCheck{ID: "csr-approval-rbac", Title: "Kubelet CSR auto-approval RBAC", Dimension: "rotation", Source: domain.CertSourceAPI, ObservedAt: e.observed()}
	if e.bindingIssue != nil {
		c.State = domain.CheckError
		c.Detail = e.bindingIssue.Message
		c.Action = "Grant get on clusterrolebindings to this identity, or check the bindings with an admin."
		return c
	}
	var missing []string
	for _, b := range e.bindings {
		if b.Skipped {
			c.State = domain.CheckNotApplicable
			c.Detail = b.SkipReason
			return c
		}
		if !b.Present || b.Misconfigured {
			missing = append(missing, b.ClusterRoleBinding)
		}
	}
	if len(missing) > 0 {
		c.State = domain.CheckCritical
		c.Detail = "Missing or misconfigured: " + strings.Join(missing, ", ")
		c.Action = "Compare with the kubeadm documentation for kubelet certificate rotation; Biebie Kube does not change RBAC."
		return c
	}
	c.State = domain.CheckOK
	c.Detail = "kubeadm auto-approval bindings are present."
	return c
}

func csrRotationCheck(e *evidence) domain.CertCheck {
	c := domain.CertCheck{ID: "csr-rotation", Title: "Kubelet client CSR rotation", Dimension: "rotation", Source: domain.CertSourceAPI}
	if !UsesCSRKubeletRotation(e.provider.Distribution) {
		c.State = domain.CheckNotApplicable
		c.Detail = fmt.Sprintf("%s issues kubelet certificates from its supervisor; rotation happens on service restart, not through CSRs.", distributionLabel(e.provider.Distribution))
		return c
	}
	if e.csrIssue != nil {
		c.State = domain.CheckError
		c.Detail = e.csrIssue.Message
		c.Action = "Grant list on certificatesigningrequests to this identity."
		return c
	}
	c.ObservedAt = e.observed()
	var stale, denied, recent int
	for _, csr := range e.csrs {
		if csr.SignerName != csrSignerKubeletClient {
			continue
		}
		switch {
		case csr.State == "denied" || csr.State == "failed":
			denied++
		case csr.State == "pending" && e.now.Sub(csr.CreatedAt) > pendingCSRAge:
			stale++
		case csr.State == "issued" && e.now.Sub(csr.CreatedAt) <= csrcleanerTTL:
			recent++
		}
	}
	switch {
	case denied > 0:
		c.State = domain.CheckCritical
		c.Detail = fmt.Sprintf("%d kubelet client CSR(s) denied or failed.", denied)
	case stale > 0:
		c.State = domain.CheckWarning
		c.Detail = fmt.Sprintf("%d kubelet client CSR(s) pending for more than %s.", stale, pendingCSRAge)
	case recent > 0:
		c.State = domain.CheckOK
		c.Detail = fmt.Sprintf("%d kubelet client CSR(s) issued within the last hour.", recent)
	default:
		c.State = domain.CheckUnknown
		c.Detail = "No pending or denied CSRs. This does not show rotation works: issued CSRs are deleted after about an hour."
		c.Action = "Configure Prometheus kubelet metrics in settings for continuous rotation evidence."
	}
	return c
}

func expirationEventsCheck(e *evidence) domain.CertCheck {
	c := domain.CertCheck{ID: "rke2-expiration-events", Title: "CertificateExpirationWarning events", Dimension: "expiry", Source: domain.CertSourceEvent}
	if e.provider.Distribution != domain.KubeDistributionRKE2 && e.provider.Distribution != domain.KubeDistributionK3s {
		c.State = domain.CheckNotApplicable
		c.Detail = "Only RKE2 and k3s record these events."
		return c
	}
	if e.eventsIssue != nil {
		c.State = domain.CheckError
		c.Detail = e.eventsIssue.Message
		c.Action = "Grant list on events to this identity."
		return c
	}
	c.ObservedAt = e.observed()
	if len(e.events) == 0 {
		c.State = domain.CheckUnknown
		c.Detail = "No warnings in the retained events. Events expire after about an hour by default, so this is not proof that no certificate is inside the renewal window."
		return c
	}
	var nodes []string
	for _, ev := range e.events {
		nodes = append(nodes, ev.Node)
	}
	c.State = domain.CheckWarning
	c.Detail = fmt.Sprintf("Certificates inside the renewal window on: %s.", strings.Join(nodes, ", "))
	c.Action = rancherAdvisory(e.provider, domain.NodeRotation{State: domain.RotationDue})
	return c
}

func metricsCheck(e *evidence) domain.CertCheck {
	c := domain.CertCheck{ID: "kubelet-metrics", Title: "Kubelet certificate metrics (Prometheus)", Dimension: "rotation", Source: domain.CertSourceMetrics}
	if !e.metricsConfigured {
		c.State = domain.CheckNotConfigured
		c.Detail = "Optional. Point Biebie Kube at an in-cluster Prometheus to read kubelet certificate TTL and renewal errors."
		return c
	}
	if e.metricsErr != nil {
		c.State = domain.CheckError
		c.Detail = "Prometheus query failed: " + e.metricsErr.Error()
		c.Action = "Check the Prometheus service settings and that this identity may get services/proxy on it."
		return c
	}
	c.ObservedAt = e.observed()
	withTTL, failing := 0, 0
	for _, m := range e.metrics {
		if m.TTLSeconds != nil {
			withTTL++
		}
		if m.RenewErrors != nil && *m.RenewErrors > 0 {
			failing++
		}
	}
	applicable := 0
	for _, n := range e.nodes {
		if n.Coverage != domain.NodeCoverageNotApplicable {
			applicable++
		}
	}
	c.Detail = fmt.Sprintf("Finite kubelet TTL for %d of %d node(s); missing or infinite values count as unknown.", withTTL, applicable)
	switch {
	case failing > 0:
		c.State = domain.CheckCritical
		c.Detail += fmt.Sprintf(" Renewal errors on %d node(s).", failing)
	case withTTL == 0:
		c.State = domain.CheckUnknown
	case withTTL < applicable:
		c.State = domain.CheckUnknown
	default:
		c.State = domain.CheckOK
	}
	return c
}
