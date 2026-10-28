package certhealth

import (
	"testing"
	"time"

	"biebie-kube/internal/domain"
)

const rke2ServerCheck = `server1@server1:~$ sudo rke2 certificate check
INFO[0000] Server detected, checking agent and server certificates 
INFO[0000] client-scheduler.crt: certificate system:kube-scheduler (ClientAuth) is ok, expires at 2027-06-17T07:19:42Z 
INFO[0000] client-scheduler.crt: certificate rke2-client-ca@1781684382 (CertSign) is ok, expires at 2036-06-14T07:19:42Z 
INFO[0000] client-kubelet.crt: certificate system:node:server1 (ClientAuth) is ok, expires at 2027-06-23T01:04:21Z 
INFO[0000] client-kubelet.crt: certificate rke2-client-ca@1781684382 (CertSign) is ok, expires at 2036-06-14T07:19:42Z 
INFO[0000] serving-kubelet.crt: certificate server1 (ServerAuth) is ok, expires at 2027-06-23T01:04:21Z 
INFO[0000] serving-kubelet.crt: certificate rke2-server-ca@1781684382 (CertSign) is ok, expires at 2036-06-14T07:19:42Z 
INFO[0000] server-client.crt: certificate etcd-server (ServerAuth,ClientAuth) is ok, expires at 2027-06-17T07:19:42Z 
INFO[0000] server-client.crt: certificate etcd-server-ca@1781684382 (CertSign) is ok, expires at 2036-06-14T07:19:42Z 
`

const rke2TableCheck = `FILENAME               SUBJECT                     USAGES                 EXPIRES                  RESIDUAL TIME   STATUS
--------               -------                     ------                 -------                  -------------   ------
client-scheduler.crt   system:kube-scheduler       ClientAuth             Jun 17, 2027 07:19 UTC   233d            OK
client-scheduler.crt   rke2-client-ca@1781684382   CertSign               Jun 14, 2036 07:19 UTC   9y              OK
client-kubelet.crt     system:node:server1         ClientAuth             Jun 23, 2027 01:04 UTC   239d            OK
client-kubelet.crt     rke2-client-ca@1781684382   CertSign               Jun 14, 2036 07:19 UTC   9y              OK
server-client.crt      etcd-server                 ServerAuth,ClientAuth  Jun 17, 2027 07:19 UTC   233d            OK
server-client.crt      etcd-server-ca@1781684382   CertSign               Jun 14, 2036 07:19 UTC   9y              OK
`

var testNow = time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)

func importText(t *testing.T, node, text string, known []string) ImportOutcome {
	t.Helper()
	return ParseImport("c1", domain.CertImportRequest{NodeName: node, Kind: domain.CertImportAuto, Text: text}, known, testNow, domain.DefaultCertThresholds())
}

func TestParseCertificateCheckGroupsLeafAndChain(t *testing.T) {
	files := ParseRancherCertificateCheck(rke2ServerCheck)
	if len(files) != 4 {
		t.Fatalf("expected 4 files, got %d: %+v", len(files), files)
	}
	for _, f := range files {
		if f.Leaf.IsCA {
			t.Fatalf("%s: leaf should not be the CA: %+v", f.File, f.Leaf)
		}
		if len(f.Chain) != 1 || !f.Chain[0].IsCA {
			t.Fatalf("%s: expected one CA in the chain, got %+v", f.File, f.Chain)
		}
	}
	etcd := files[3]
	if etcd.File != "server-client.crt" || len(etcd.Leaf.Usages) != 2 || etcd.Chain[0].Subject != "etcd-server-ca@1781684382" {
		t.Fatalf("unexpected etcd file: %+v", etcd)
	}
}

func TestParseCertificateCheckTableOutput(t *testing.T) {
	files := ParseRancherCertificateCheck(rke2TableCheck)
	if len(files) != 3 {
		t.Fatalf("expected 3 files, got %d: %+v", len(files), files)
	}
	kubelet := files[1]
	want := time.Date(2027, 6, 23, 1, 4, 0, 0, time.UTC)
	if kubelet.Leaf.Subject != "system:node:server1" || !kubelet.Leaf.Expires.Equal(want) {
		t.Fatalf("unexpected kubelet leaf: %+v", kubelet.Leaf)
	}
	if len(kubelet.Chain) != 1 || kubelet.Chain[0].Subject != "rke2-client-ca@1781684382" {
		t.Fatalf("unexpected chain: %+v", kubelet.Chain)
	}
}

func TestDuplicateFileEntriesAreLeafAndChainNotCopies(t *testing.T) {
	// CA printed first, then the leaf, then the leaf again from the server
	// copy: one file, one leaf, one CA.
	text := `client-kubelet.crt: certificate rke2-client-ca@1 (CertSign) is ok, expires at 2036-06-14T07:19:42Z
client-kubelet.crt: certificate system:node:a (ClientAuth) is ok, expires at 2027-06-23T01:04:21Z
client-kubelet.crt: certificate system:node:a (ClientAuth) is ok, expires at 2027-05-01T00:00:00Z`
	files := ParseRancherCertificateCheck(text)
	if len(files) != 1 {
		t.Fatalf("expected one file, got %+v", files)
	}
	f := files[0]
	if f.Leaf.Subject != "system:node:a" || len(f.Chain) != 1 || f.Chain[0].Subject != "rke2-client-ca@1" {
		t.Fatalf("expected leaf with CA chain, got %+v", f)
	}
	if !f.Leaf.Expires.Equal(time.Date(2027, 5, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("merged leaf should keep the earlier expiry, got %v", f.Leaf.Expires)
	}
}

func TestImportRKE2CertificateCheck(t *testing.T) {
	out := importText(t, "", rke2ServerCheck, nil)
	if len(out.Issues) != 0 {
		t.Fatalf("unexpected issues: %+v", out.Issues)
	}
	counts := map[domain.CertType]int{}
	for _, r := range out.Records {
		counts[r.Type]++
		if r.Node != "server1" {
			t.Fatalf("record %q should belong to server1, got %q", r.Name, r.Node)
		}
		if r.Status != domain.CertStatusHealthy || r.Freshness != domain.FreshnessFresh || r.Provenance == "" {
			t.Fatalf("record %q: %+v", r.Name, r)
		}
	}
	if counts[domain.CertTypeKubeletClient] != 1 || counts[domain.CertTypeKubeletServing] != 1 ||
		counts[domain.CertTypeRancherComponent] != 2 || counts[domain.CertTypeRancherCA] != 3 {
		t.Fatalf("unexpected type counts: %+v", counts)
	}
}

func TestImportCertificateCheckRejectsOtherNode(t *testing.T) {
	out := importText(t, "server2", rke2ServerCheck, nil)
	if len(out.Issues) == 0 || out.Issues[0].Code != "subject_mismatch" {
		t.Fatalf("expected subject_mismatch, got %+v", out.Issues)
	}
}

func TestImportResolvesNodeNameToClusterNode(t *testing.T) {
	out := importText(t, "", rke2ServerCheck, []string{"server1.example.internal", "agent1.example.internal"})
	if len(out.Issues) != 0 || out.Node != "server1.example.internal" {
		t.Fatalf("expected canonical node name, got %q %+v", out.Node, out.Issues)
	}
	for _, r := range out.Records {
		if r.Node != "server1.example.internal" {
			t.Fatalf("record %q has node %q", r.Name, r.Node)
		}
	}
}

func TestImportWithoutHostnameRequiresNode(t *testing.T) {
	kubeadm := `CERTIFICATE                EXPIRES                  RESIDUAL TIME   CERTIFICATE AUTHORITY   EXTERNALLY MANAGED
admin.conf                 Oct 20, 2027 10:00 UTC   358d            ca                      no
apiserver                  Oct 20, 2027 10:00 UTC   358d            ca                      no`
	out := importText(t, "", kubeadm, []string{"cp1", "worker1"})
	if !out.NodeRequired || len(out.Records) != 0 || out.Issues[0].Code != "node_required" {
		t.Fatalf("expected node_required, got %+v", out)
	}
	out = importText(t, "cp1", kubeadm, []string{"cp1", "worker1"})
	if len(out.Issues) != 0 || len(out.Records) != 2 || out.Records[0].Node != "cp1" {
		t.Fatalf("expected records on cp1, got %+v", out)
	}

	openssl := `notBefore=Jan  1 00:00:00 2026 GMT
notAfter=Jan  1 00:00:00 2028 GMT
subject=CN = kube-apiserver
issuer=CN = kubernetes`
	out = importText(t, "", openssl, []string{"cp1"})
	if !out.NodeRequired {
		t.Fatalf("a non-kubelet openssl paste must require a node, got %+v", out)
	}
	out = importText(t, "cp1", openssl, []string{"cp1"})
	if len(out.Records) != 1 || out.Records[0].Type != domain.CertTypeOpenSSLLeaf || out.Records[0].Issuer != "CN = kubernetes" {
		t.Fatalf("unexpected openssl record: %+v", out)
	}
}

func TestImportPromptHostOnlyCountsWhenItIsANode(t *testing.T) {
	kubeadm := `root@cp1:~# kubeadm certs check-expiration
admin.conf                 Oct 20, 2027 10:00 UTC   358d            ca                      no`
	out := importText(t, "", kubeadm, []string{"cp1"})
	if len(out.Issues) != 0 || out.Node != "cp1" {
		t.Fatalf("expected node from prompt, got %+v", out)
	}
	out = importText(t, "", kubeadm, []string{"other"})
	if !out.NodeRequired {
		t.Fatalf("a prompt naming no cluster node must not be trusted, got %+v", out)
	}
}

func TestImportK3sAgentCheckWithWarningAndExpiredLines(t *testing.T) {
	pasted := `$ sudo k3s certificate check
INFO[0000] Agent detected, checking agent certificates
WARN[0000] client-kubelet.crt: certificate system:node:edge-1 (ClientAuth) will expire within 30 days at 2026-11-05T00:00:00Z
INFO[0000] client-kubelet.crt: certificate k3s-client-ca@1700000000 (CertSign) is ok, expires at 2033-11-12T00:00:00Z
ERRO[0000] client-kube-proxy.crt: certificate system:kube-proxy (ClientAuth) expired at 2026-10-01T00:00:00Z
`
	out := importText(t, "", pasted, nil)
	if len(out.Issues) != 0 {
		t.Fatalf("unexpected issues: %+v", out.Issues)
	}
	if len(out.Records) != 3 {
		t.Fatalf("expected 3 records, got %d: %+v", len(out.Records), out.Records)
	}
	byName := map[string]domain.CertRecord{}
	for _, r := range out.Records {
		byName[r.Name] = r
		if r.Node != "edge-1" {
			t.Fatalf("record %q should belong to edge-1, got %q", r.Name, r.Node)
		}
	}
	if got := byName["client-kubelet.crt"].Status; got != domain.CertStatusWarning {
		t.Fatalf("kubelet cert expiring in 9 days should be warning, got %s", got)
	}
	if got := byName["client-kube-proxy.crt"].Status; got != domain.CertStatusExpired {
		t.Fatalf("kube-proxy cert should be expired, got %s", got)
	}
	if byName["k3s-client-ca"].Type != domain.CertTypeRancherCA {
		t.Fatalf("expected k3s-client-ca CA record, got %+v", byName)
	}
}

func TestImportRejectsPrivateKey(t *testing.T) {
	out := importText(t, "n1", "-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----", nil)
	if len(out.Issues) == 0 || out.Issues[0].Code != "invalid" {
		t.Fatalf("expected private key paste to be rejected, got %+v", out)
	}
}
