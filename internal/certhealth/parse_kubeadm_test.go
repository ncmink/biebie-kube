package certhealth

import (
	"testing"
	"time"

	"biebie-kube/internal/domain"
)

func TestParseKubeadmCheckExpirationWithNoiseAndHeader(t *testing.T) {
	pasted := `sudo kubeadm certs check-expiration
[check-expiration] Reading configuration from the cluster...
[check-expiration] FYI: You can look at this config file with 'kubectl -n kube-system get cm kubeadm-config -o yaml'
W1026 10:05:32.905895  861796 utils.go:69] The recommended value for "clusterCIDR" in "KubeProxyConfiguration" is: 10.245.0.0/16; the provided value is: 10.244.0.0/15

CERTIFICATE                EXPIRES                  RESIDUAL TIME   CERTIFICATE AUTHORITY   EXTERNALLY MANAGED
admin.conf                 Sep 24, 2027 06:16 UTC   332d            ca                      no      
apiserver                  Sep 24, 2027 06:16 UTC   332d            ca                      no      
apiserver-etcd-client      Sep 24, 2027 06:16 UTC   332d            etcd-ca                 no      
apiserver-kubelet-client   Sep 24, 2027 06:16 UTC   332d            ca                      no      
controller-manager.conf    Sep 24, 2027 06:16 UTC   332d            ca                      no      
etcd-healthcheck-client    Sep 24, 2027 06:16 UTC   332d            etcd-ca                 no      
etcd-peer                  Sep 24, 2027 06:16 UTC   332d            etcd-ca                 no      
etcd-server                Sep 24, 2027 06:16 UTC   332d            etcd-ca                 no      
front-proxy-client         Sep 24, 2027 06:16 UTC   332d            front-proxy-ca          no      
scheduler.conf             Sep 24, 2027 06:16 UTC   332d            ca                      no      
super-admin.conf           Sep 24, 2027 06:16 UTC   332d            ca                      no      

CERTIFICATE AUTHORITY   EXPIRES                  RESIDUAL TIME   EXTERNALLY MANAGED
ca                      Sep 21, 2035 06:43 UTC   8y              no      
etcd-ca                 Sep 21, 2035 06:43 UTC   8y              no      
front-proxy-ca          Sep 21, 2035 06:43 UTC   8y              no`

	rows := ParseKubeadmCheckExpiration(pasted)
	if len(rows) != 14 {
		t.Fatalf("expected 14 rows (11 certs + 3 CAs), got %d: %+v", len(rows), rows)
	}
	for _, r := range rows {
		if r.Expires.IsZero() || r.Expires.Year() < 2027 {
			t.Fatalf("row %q has bad Expires %v", r.Name, r.Expires)
		}
		if r.Name == "sudo" || r.Name == "[check-expiration]" || r.Name == "W1026" {
			t.Fatalf("noise line leaked as cert row: %+v", r)
		}
	}

	now := time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)
	out := ParseImport("c1", domain.CertImportRequest{
		NodeName: "cp1",
		Kind:     domain.CertImportAuto,
		Text:     pasted,
	}, nil, now, domain.DefaultCertThresholds())
	records, issues := out.Records, out.Issues
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if len(records) != 14 {
		t.Fatalf("expected 14 records, got %d", len(records))
	}
	for _, rec := range records {
		if rec.Status != domain.CertStatusHealthy {
			t.Fatalf("record %q expected healthy, got %s (days=%v)", rec.Name, rec.Status, rec.DaysRemaining)
		}
	}
}

func TestAutoDetectOpenSSLWithNodeFromSubject(t *testing.T) {
	pasted := `notBefore=Jul  7 23:37:57 2026 GMT
notAfter=Jul  7 23:37:57 2027 GMT
subject=O=system:nodes, CN=system:node:node81876-tt-shared-dev-cluster.th1.proen.cloud`

	now := time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)
	out := ParseImport("c1", domain.CertImportRequest{
		Kind: domain.CertImportAuto,
		Text: pasted,
	}, nil, now, domain.DefaultCertThresholds())
	records, issues := out.Records, out.Issues
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if records[0].Node != "node81876-tt-shared-dev-cluster.th1.proen.cloud" {
		t.Fatalf("expected node auto-extracted from subject, got %q", records[0].Node)
	}
	if records[0].Status != domain.CertStatusHealthy {
		t.Fatalf("expected healthy, got %s", records[0].Status)
	}
}

func TestAutoDetectOpenSSLRKE2PathInPaste(t *testing.T) {
	pasted := `server1@server1:~$ sudo openssl x509 \
  -in /var/lib/rancher/rke2/agent/client-kubelet.crt \
  -noout -dates -subject
notBefore=Jun 23 01:04:21 2026 GMT
notAfter=Jun 23 01:04:21 2027 GMT
subject=O = system:nodes, CN = system:node:server1`

	now := time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)
	out := ParseImport("c1", domain.CertImportRequest{
		Kind: domain.CertImportAuto,
		Text: pasted,
	}, nil, now, domain.DefaultCertThresholds())
	records, issues := out.Records, out.Issues
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if records[0].Node != "server1" {
		t.Fatalf("expected server1, got %q", records[0].Node)
	}
	if records[0].Name != KubeletClientCertNameRancher {
		t.Fatalf("expected RKE2 cert name, got %q", records[0].Name)
	}
}
