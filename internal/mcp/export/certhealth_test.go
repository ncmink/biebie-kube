package export

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"biebie-kube/internal/domain"
)

func TestCertHealthFromReportPrivacyAllowlist(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	notAfter := now.Add(24 * time.Hour)
	days := 1
	secret := "-----BEGIN PRIVATE KEY-----"
	report := domain.CertHealthReport{
		ClusterID: "cluster-a", SessionEpoch: "ep-1", CollectedAt: now,
		Thresholds: domain.DefaultCertThresholds(),
		Overall:    domain.DimensionWarning,
		Dimensions: domain.CertDimensions{
			Expiry:    domain.CertDimension{State: domain.DimensionWarning, Summary: secret},
			Rotation:  domain.CertDimension{State: domain.DimensionUnknown, Summary: "rm -rf /"},
			Coverage:  domain.CertDimension{State: domain.DimensionIncomplete, Summary: "/etc/kubernetes"},
			Freshness: domain.CertDimension{State: domain.DimensionCritical, Summary: "arn:aws:iam::123:user/admin"},
		},
		WorstStatus: domain.CertStatusCritical,
		Provider: domain.CertProvider{
			Distribution: domain.KubeDistributionEKS,
			Signals:      []string{"/var/lib/kubelet", "prometheus://user:pass@prometheus:9090"},
			RenewalWindowNote: "run openssl on node",
		},
		Settings: domain.CertHealthSettings{
			Prometheus: &domain.PrometheusRef{Namespace: "monitoring", Service: "prometheus", Port: "9090"},
		},
		Commands: []domain.CertCommand{{ID: "x", Title: "t", Command: "ssh root@node"}},
		Records: []domain.CertRecord{{
			Type: domain.CertTypeKubeletClient, Name: "kubelet-client",
			Node: "worker-1", Subject: "CN=evil", Issuer: "O=Bad",
			DNSNames: []string{"admin.evil"}, NotAfter: &notAfter, DaysRemaining: &days,
			Status: domain.CertStatusCritical, Provenance: secret, Reason: secret,
			Source: domain.CertSourceImported, Freshness: domain.FreshnessStale, Verified: false,
			FileHealth: &domain.CertFileHealth{SymlinkTarget: "/etc/shadow"},
			Chain:      []domain.CertChainEntry{{Subject: "CN=root"}},
		}},
		CSRs: []domain.CSRRecord{{
			Name: "csr-1", SignerName: "kubernetes.io/kubelet-serving",
			Requestor: "system:node:worker-1", Groups: []string{"system:nodes"},
			State: "Pending", ConditionReason: secret, NodeName: "worker-1",
		}},
		Bindings: []domain.RotationBinding{
			{Present: true, Detail: secret, Subjects: []string{"admin@example.com"}},
		},
		Nodes: []domain.NodeCertSummary{{
			NodeName: "worker-1", DisplayName: "worker-1", CoverageReason: secret, Advisory: secret,
			KubeletClient: &domain.CertRecord{Subject: secret},
			Rotation:      domain.NodeRotation{Reason: secret},
		}},
		Checks: []domain.CertCheck{
			{ID: "eks.control_plane", Title: "EKS control plane", Dimension: "expiry", State: domain.CheckProviderManaged, Detail: secret, Action: "kubectl get csr"},
		},
		Findings: []domain.IncidentFinding{{
			RuleID: "cert-expired", Summary: secret, Explanation: secret, PossibleCauses: []string{secret},
		}},
		Issues: []domain.IncidentIssue{{Scope: "csr", Code: "rbac_denied", Message: secret}},
		Coverage: domain.IncidentCoverage{State: domain.CoveragePartial, Missing: []string{"nodes"}},
	}

	out := CertHealthFromReport(report, CertHealthOptions{ExposeNodeIdentity: true})
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, leak := range []string{
		secret, "admin@example.com", "arn:aws:iam", "PRIVATE KEY", "CN=evil",
		"/etc/shadow", "/var/lib/kubelet", "user:pass", "ssh root", "rm -rf",
		"kubectl get csr", "admin.evil", "system:node",
	} {
		if strings.Contains(s, leak) {
			t.Fatalf("payload leaked %q", leak)
		}
	}
	if len(out.BindingSummary) != 1 {
		t.Fatalf("expected binding summary row")
	}
}