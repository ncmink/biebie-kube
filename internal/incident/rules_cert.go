package incident

import (
	"fmt"
	"strconv"
	"time"

	"biebie-kube/internal/domain"
)

// certRules adds certificate findings when cert evidence is present on the bundle.
func certRules(bundle EvidenceBundle) []domain.IncidentFinding {
	if bundle.CertCSRs == nil && bundle.CertClient == nil {
		return nil
	}
	var out []domain.IncidentFinding
	if bundle.Node != nil && bundle.CertClient != nil {
		if bundle.CertClient.Status == domain.CertStatusExpired && !bundle.Node.Ready {
			out = append(out, domain.IncidentFinding{
				RuleID:          "cert.kubelet_client_expired_node_not_ready",
				Severity:        domain.SeverityCritical,
				Summary:         "Kubelet client certificate appears expired and the node is not Ready",
				Explanation:     "An expired kubelet client certificate prevents the kubelet from authenticating to the API server.",
				ConfidenceClass: domain.IncidentConfidenceConfirmed,
				ObservedFacts: []string{
					fmt.Sprintf("Ready=%v", bundle.Node.Ready),
					fmt.Sprintf("Kubelet client NotAfter: %v", bundle.CertClient.NotAfter),
				},
				Facts: certExpiryFacts(bundle),
				NextSteps: []string{
					"List pending CSRs for this node",
					"Check kubelet logs for certificate rotation errors",
					"Verify kubeadm auto-approve certificate rotation binding",
				},
			})
		}
	}
	for _, csr := range bundle.CertCSRs {
		if csr.State == "denied" || csr.State == "failed" {
			out = append(out, domain.IncidentFinding{
				RuleID:          "cert.rotation_failed",
				Severity:        domain.SeverityCritical,
				Summary:         fmt.Sprintf("Certificate signing request %q %s", csr.Name, csr.State),
				Explanation:     "A denied or failed CSR blocks kubelet certificate rotation.",
				ConfidenceClass: domain.IncidentConfidenceConfirmed,
				Facts:           []domain.IncidentFact{fact(FactCSR, csr.Name), fact(FactCSRState, csr.State)},
				NextSteps:       []string{"Inspect CSR conditions and kube-controller-manager logs"},
			})
		}
	}
	return out
}

func certExpiryFacts(bundle EvidenceBundle) []domain.IncidentFact {
	out := []domain.IncidentFact{fact(FactNodeReady, strconv.FormatBool(bundle.Node.Ready))}
	if bundle.CertClient.NotAfter != nil {
		out = append(out, fact(FactCertNotAfter, bundle.CertClient.NotAfter.UTC().Format(time.RFC3339)))
	}
	return out
}
