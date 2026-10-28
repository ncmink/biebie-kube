package certhealth

import (
	"fmt"
	"strings"
	"time"

	"biebie-kube/internal/domain"
)

const pendingCSRAge = 24 * time.Hour

// BuildFindings runs cluster-level certificate rules on a collected report.
func BuildFindings(report domain.CertHealthReport, nodes []domain.NodeDetail) []domain.IncidentFinding {
	var out []domain.IncidentFinding
	out = append(out, expiredFindings(report.Records)...)
	out = append(out, expiringFindings(report.Records)...)
	out = append(out, csrFindings(report.CSRs)...)
	out = append(out, bindingFindings(report.Bindings, report.CSRs)...)
	out = append(out, nodeImportFindings(report.Nodes, report.Commands)...)
	out = append(out, nodeAuthFindings(nodes, report.CSRs)...)
	out = append(out, endpointTLSFindings(report.Checks)...)
	out = append(out, renewalDueFindings(report.Provider, report.Nodes)...)
	return out
}

func endpointTLSFindings(checks []domain.CertCheck) []domain.IncidentFinding {
	for _, c := range checks {
		if c.ID != "api-endpoint-tls" || c.State != domain.CheckError {
			continue
		}
		steps := []string{"Biebie Kube does not skip TLS verification; fix the trust configuration instead."}
		if c.Action != "" {
			steps = append([]string{c.Action}, steps...)
		}
		return []domain.IncidentFinding{{
			RuleID:          "cert.endpoint_tls_unverified",
			Severity:        domain.SeverityWarning,
			Summary:         "The API endpoint certificate could not be verified",
			Explanation:     c.Detail,
			ConfidenceClass: domain.IncidentConfidenceConfirmed,
			NextSteps:       steps,
		}}
	}
	return nil
}

func renewalDueFindings(p domain.CertProvider, nodes []domain.NodeCertSummary) []domain.IncidentFinding {
	var due []string
	advisory := ""
	for _, n := range nodes {
		if n.Rotation.State == domain.RotationDue || (n.Rotation.State == domain.RotationStalled && n.Advisory != "") {
			due = append(due, n.DisplayName)
			advisory = n.Advisory
		}
	}
	if len(due) == 0 {
		return nil
	}
	return []domain.IncidentFinding{{
		RuleID:          "cert.renewal_restart_due",
		Severity:        domain.SeverityWarning,
		Summary:         fmt.Sprintf("Certificates are inside the %d-day renewal window on: %s", p.RenewalWindowDays, strings.Join(due, ", ")),
		Explanation:     p.RenewalWindowNote,
		ConfidenceClass: domain.IncidentConfidenceConfirmed,
		ObservedFacts:   due,
		NextSteps:       []string{advisory},
	}}
}

func daysText(d *int) string {
	if d == nil {
		return "an unknown number of"
	}
	return fmt.Sprintf("%d", *d)
}

func expiredFindings(records []domain.CertRecord) []domain.IncidentFinding {
	var out []domain.IncidentFinding
	for _, rec := range records {
		if rec.Status != domain.CertStatusExpired {
			continue
		}
		out = append(out, domain.IncidentFinding{
			RuleID:          "cert.expired",
			Severity:        domain.SeverityCritical,
			Summary:         fmt.Sprintf("%s certificate %q has expired", rec.Type, rec.Name),
			Explanation:     "An expired certificate can stop kubelet or control plane components from authenticating.",
			ConfidenceClass: domain.IncidentConfidenceConfirmed,
			ObservedFacts:   []string{fmt.Sprintf("NotAfter: %v", rec.NotAfter)},
			NextSteps: []string{
				"For kubelet client certs, verify rotation and pending CSRs",
				"For kubeadm control plane certs, run kubeadm certs check-expiration on a control-plane host",
			},
		})
	}
	return out
}

func expiringFindings(records []domain.CertRecord) []domain.IncidentFinding {
	var out []domain.IncidentFinding
	for _, rec := range records {
		switch rec.Status {
		case domain.CertStatusWarning:
			out = append(out, domain.IncidentFinding{
				RuleID:          "cert.expiring_soon",
				Severity:        domain.SeverityWarning,
				Summary:         fmt.Sprintf("%s %q expires within the warning window", rec.Type, rec.Name),
				Explanation:     "Plan renewal or verify automatic rotation before the certificate expires.",
				ConfidenceClass: domain.IncidentConfidenceConfirmed,
				NextSteps:       []string{"Confirm automatic rotation is enabled", "Watch for pending CSRs"},
			})
		case domain.CertStatusCritical:
			out = append(out, domain.IncidentFinding{
				RuleID:          "cert.expiring_soon",
				Severity:        domain.SeverityCritical,
				Summary:         fmt.Sprintf("%s %q expires in %s days", rec.Type, rec.Name, daysText(rec.DaysRemaining)),
				Explanation:     "This certificate is in the critical window; rotation or renewal is urgent.",
				ConfidenceClass: domain.IncidentConfidenceConfirmed,
				NextSteps:       []string{"Inspect kubelet or control plane logs", "List pending CSRs"},
			})
		}
	}
	return out
}

func csrFindings(csrs []domain.CSRRecord) []domain.IncidentFinding {
	var out []domain.IncidentFinding
	now := time.Now()
	for _, csr := range csrs {
		if csr.State != "pending" {
			continue
		}
		if csr.SignerName != csrSignerKubeletClient {
			continue
		}
		if now.Sub(csr.CreatedAt) < pendingCSRAge {
			continue
		}
		out = append(out, domain.IncidentFinding{
			RuleID:          "cert.csr_pending",
			Severity:        domain.SeverityWarning,
			Summary:         fmt.Sprintf("Kubelet client CSR %q pending for %s", csr.Name, csr.Age),
			Explanation:     "A long-pending CSR may mean auto-approval is missing or the controller is unhealthy.",
			ConfidenceClass: domain.IncidentConfidenceConfirmed,
			ObservedFacts:   []string{fmt.Sprintf("Requestor: %s", csr.Requestor), fmt.Sprintf("Node: %s", csr.NodeName)},
			NextSteps: []string{
				"Verify kubeadm auto-approve bindings",
				"Approve manually only after verifying the requestor identity (outside Biebie Kube)",
			},
		})
	}
	return out
}

func bindingFindings(bindings []domain.RotationBinding, csrs []domain.CSRRecord) []domain.IncidentFinding {
	hasPending := false
	for _, csr := range csrs {
		if csr.State == "pending" && csr.SignerName == csrSignerKubeletClient {
			hasPending = true
			break
		}
	}
	if !hasPending {
		return nil
	}
	for _, b := range bindings {
		if b.Skipped {
			continue
		}
		if b.ClusterRoleBinding == "kubeadm:node-autoapprove-certificate-rotation" && (!b.Present || b.Misconfigured) {
			return []domain.IncidentFinding{{
				RuleID:          "cert.rotation_approval_missing",
				Severity:        domain.SeverityCritical,
				Summary:         "Kubelet certificate rotation auto-approval is missing or misconfigured",
				Explanation:     "Without this binding, kubelet client CSRs may stay pending until certificates expire.",
				ConfidenceClass: domain.IncidentConfidenceSupported,
				ObservedFacts:   []string{b.Detail},
				NextSteps: []string{
					"Compare ClusterRoleBinding kubeadm:node-autoapprove-certificate-rotation with kubeadm documentation",
					"Review pending CSRs for affected nodes",
				},
			}}
		}
	}
	return nil
}

func nodeImportFindings(nodes []domain.NodeCertSummary, commands []domain.CertCommand) []domain.IncidentFinding {
	var missing []string
	for _, n := range nodes {
		if n.Coverage == domain.NodeCoverageUnchecked || n.Coverage == domain.NodeCoverageStale {
			missing = append(missing, fmt.Sprintf("%s (%s, %s)", n.DisplayName, n.Role, n.Coverage))
		}
	}
	if len(missing) == 0 {
		return nil
	}
	runStep := "On each unchecked node, run: " + OpenSSLKubeletClientCommand(KubeletClientCertPathKubeadm)
	for _, c := range commands {
		if c.Scope == "every node" {
			runStep = "On each unchecked node, run: " + c.Command
			break
		}
	}
	return []domain.IncidentFinding{{
		RuleID:          "cert.node_data_unavailable",
		Severity:        domain.SeverityInfo,
		Summary:         fmt.Sprintf("Kubelet client cert has no current data on: %s", strings.Join(missing, ", ")),
		Explanation:     "Biebie Kube does not connect to nodes. These nodes count as incomplete, not healthy, until current data arrives from a paste, an event or Prometheus.",
		ConfidenceClass: domain.IncidentConfidenceConfirmed,
		ObservedFacts:   missing,
		NextSteps: []string{
			runStep,
			"Click Paste command output and paste the result. Choose the node when the output does not name it.",
		},
	}}
}

func nodeAuthFindings(nodes []domain.NodeDetail, csrs []domain.CSRRecord) []domain.IncidentFinding {
	var out []domain.IncidentFinding
	for _, node := range nodes {
		if node.Ready {
			continue
		}
		msg := readyMessage(node.Conditions)
		if !authLike(msg) {
			continue
		}
		out = append(out, domain.IncidentFinding{
			RuleID:          "cert.kubelet_auth_error",
			Severity:        domain.SeverityCritical,
			Summary:         fmt.Sprintf("Node %q is not Ready with a certificate-related message", node.Name),
			Explanation:     "Kubelet authentication failures often follow expired or unrotated client certificates.",
			ConfidenceClass: domain.IncidentConfidenceSupported,
			ObservedFacts:   []string{msg},
			NextSteps: []string{
				"Import kubelet client certificate dates for this node",
				"Check kubelet logs for unauthorized or x509 errors",
				"List pending CSRs for this node",
			},
		})
	}
	return out
}

func readyMessage(conditions []domain.Condition) string {
	for _, c := range conditions {
		if c.Type == "Ready" {
			return c.Message
		}
	}
	return ""
}

func authLike(msg string) bool {
	folded := strings.ToLower(msg)
	return strings.Contains(folded, "unauthorized") ||
		strings.Contains(folded, "certificate") ||
		strings.Contains(folded, "x509") ||
		strings.Contains(folded, "tls")
}
