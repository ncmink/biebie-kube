package certhealth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	certificatesv1 "k8s.io/api/certificates/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"

	"biebie-kube/internal/domain"
)

// testCluster is a fake API plus a real TLS endpoint standing in for the
// API server, so endpoint verification runs a genuine handshake.
type testCluster struct {
	srv    *httptest.Server
	caPEM  []byte
	cs     *fake.Clientset
	cfg    *rest.Config
	nodes  []corev1.Node
	svc    *Service
	report domain.CertHealthReport
}

func rke2Nodes(n int, version string) []corev1.Node {
	return namedNodes(n, version, nil)
}

func namedNodes(n int, version string, labels map[string]string) []corev1.Node {
	out := make([]corev1.Node, n)
	for i := range out {
		l := map[string]string{}
		for k, v := range labels {
			l[k] = v
		}
		if i == 0 {
			l["node-role.kubernetes.io/control-plane"] = "true"
		}
		out[i] = corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("node-%d.example.internal", i+1), Labels: l},
			Status:     corev1.NodeStatus{NodeInfo: corev1.NodeSystemInfo{KubeletVersion: version}},
		}
	}
	return out
}

func newTestCluster(t *testing.T, nodes []corev1.Node, extra ...runtime.Object) *testCluster {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	t.Cleanup(srv.Close)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	objs := []runtime.Object{
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: kubeSystem, Name: kubeRootCAConfigName}, Data: map[string]string{"ca.crt": string(caPEM)}},
	}
	for i := range nodes {
		objs = append(objs, &nodes[i])
	}
	objs = append(objs, extra...)
	return &testCluster{
		srv:   srv,
		caPEM: caPEM,
		cs:    fake.NewSimpleClientset(objs...),
		cfg:   &rest.Config{Host: srv.URL, TLSClientConfig: rest.TLSClientConfig{CAData: caPEM}},
		nodes: nodes,
		svc:   NewService(nil, nil),
	}
}

func (c *testCluster) collect(t *testing.T) domain.CertHealthReport {
	t.Helper()
	c.report = c.svc.collectFrom(context.Background(), "c1", c.cs, c.cfg, time.Now().UTC())
	return c.report
}

func (c *testCluster) importRecords(node string, recs ...domain.CertRecord) {
	if c.svc.imports["c1"] == nil {
		c.svc.imports["c1"] = map[string]*nodeImportState{}
	}
	st := c.svc.imports["c1"][node]
	if st == nil {
		st = &nodeImportState{}
		c.svc.imports["c1"][node] = st
	}
	st.Records = append(st.Records, recs...)
}

// otherCAPEM is a self-signed CA unrelated to the test server certificate.
func otherCAPEM(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "unrelated-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(1, 0, 0),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func importedClient(node string, collected time.Time, days int) domain.CertRecord {
	na := time.Now().UTC().AddDate(0, 0, days)
	rec := domain.CertRecord{
		ClusterID: "c1", Node: node, Type: domain.CertTypeKubeletClient, Name: "client-kubelet.crt",
		Subject: "system:node:" + node, NotAfter: &na, Source: domain.CertSourceImported,
		Provenance: "test paste", CollectedAt: collected, Freshness: domain.FreshnessFresh,
	}
	ApplyStatus(&rec, time.Now().UTC(), domain.DefaultCertThresholds())
	return rec
}

func checkByID(r domain.CertHealthReport, id string) domain.CertCheck {
	for _, c := range r.Checks {
		if c.ID == id {
			return c
		}
	}
	return domain.CertCheck{}
}

// 1. Four RKE2 nodes, none checked: incomplete, never healthy.
func TestAcceptanceRKE2UncheckedIsIncomplete(t *testing.T) {
	c := newTestCluster(t, rke2Nodes(4, "v1.30.4+rke2r1"))
	r := c.collect(t)
	if r.Provider.Distribution != domain.KubeDistributionRKE2 {
		t.Fatalf("expected rke2, got %+v", r.Provider)
	}
	if r.NodeCoverage.Total != 4 || r.NodeCoverage.Checked != 0 {
		t.Fatalf("expected 0/4 checked, got %+v", r.NodeCoverage)
	}
	if r.Overall != domain.DimensionIncomplete {
		t.Fatalf("expected overall incomplete, got %s (%+v)", r.Overall, r.Dimensions)
	}
	if r.Dimensions.Coverage.State != domain.DimensionIncomplete || !strings.Contains(r.Dimensions.Coverage.Summary, "0/4") {
		t.Fatalf("coverage: %+v", r.Dimensions.Coverage)
	}
	for _, n := range r.Nodes {
		if n.Coverage != domain.NodeCoverageUnchecked || n.Rotation.State == domain.RotationOK {
			t.Fatalf("node %s: %+v", n.NodeName, n)
		}
	}
}

// 2. kubelet-config absent on RKE2 is not applicable, not an error.
func TestAcceptanceRKE2MissingKubeletConfigIsNotApplicable(t *testing.T) {
	c := newTestCluster(t, rke2Nodes(2, "v1.30.4+rke2r1"))
	r := c.collect(t)
	kc := checkByID(r, "kubelet-config")
	if kc.State != domain.CheckNotApplicable {
		t.Fatalf("expected not_applicable, got %+v", kc)
	}
	for _, issue := range r.Issues {
		if issue.Scope == "kubelet-config" {
			t.Fatalf("missing kubelet-config must not raise an issue: %+v", issue)
		}
	}
	for _, m := range r.Coverage.Missing {
		if m == "Kubelet config" {
			t.Fatal("kubelet config should not be listed as missing")
		}
	}
}

// 3. Unknown authority is surfaced with what was presented and what to do.
func TestAcceptanceUnknownAuthorityIsActionable(t *testing.T) {
	c := newTestCluster(t, rke2Nodes(1, "v1.30.4+rke2r1"))
	c.cfg.TLSClientConfig.CAData = otherCAPEM(t)

	r := c.collect(t)
	check := checkByID(r, "api-endpoint-tls")
	if check.State != domain.CheckError {
		t.Fatalf("expected error, got %+v", check)
	}
	var issue *domain.IncidentIssue
	for i := range r.Issues {
		if r.Issues[i].Scope == "apiserver-tls" {
			issue = &r.Issues[i]
		}
	}
	if issue == nil {
		t.Fatalf("expected an apiserver-tls issue, got %+v", r.Issues)
	}
	if issue.Code != "unknown_authority" {
		t.Fatalf("expected unknown_authority, got %+v", issue)
	}
	if !strings.Contains(issue.Message, "issued by") || !strings.Contains(issue.Message, "Next steps") {
		t.Fatalf("message is not actionable: %s", issue.Message)
	}
	if check.Action == "" {
		t.Fatal("the check must say what to do")
	}
	for _, rec := range r.Records {
		if rec.Type == domain.CertTypeAPIEndpointTLS && (rec.Verified || rec.Status == domain.CertStatusHealthy) {
			t.Fatalf("an unverified endpoint must never be healthy: %+v", rec)
		}
	}
	if r.Dimensions.Expiry.State == domain.DimensionHealthy {
		t.Fatal("a failed endpoint check must keep expiry from reading healthy")
	}
}

// 3b. Unknown authority on its own, independent of test server reuse.
func TestInspectEndpointUnknownAuthority(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	cfg := &rest.Config{Host: srv.URL} // no CA: system roots do not trust the test CA
	rec, issue := InspectAPIEndpoint(context.Background(), cfg, nil, "c1", time.Now(), domain.DefaultCertThresholds())
	if issue == nil || issue.Code != "unknown_authority" {
		t.Fatalf("expected unknown_authority, got %+v", issue)
	}
	if !strings.Contains(issue.Message, "certificate-authority-data") || !strings.Contains(issue.Message, "will not skip verification") {
		t.Fatalf("message is not actionable: %s", issue.Message)
	}
	if rec == nil || rec.Verified || rec.Status != domain.CertStatusUnknown || rec.NotAfter == nil {
		t.Fatalf("expected an unverified record with dates for diagnosis, got %+v", rec)
	}

	insecure := &rest.Config{Host: srv.URL, TLSClientConfig: rest.TLSClientConfig{Insecure: true}}
	_, issue = InspectAPIEndpoint(context.Background(), insecure, nil, "c1", time.Now(), domain.DefaultCertThresholds())
	if issue == nil || !strings.Contains(issue.Message, "insecure-skip-tls-verify") {
		t.Fatalf("insecure kubeconfig must still be verified and explained, got %+v", issue)
	}
}

// 4. A kubeconfig CA that signed the endpoint gives a verified expiry.
func TestAcceptanceValidCAGivesVerifiedExpiry(t *testing.T) {
	c := newTestCluster(t, rke2Nodes(1, "v1.30.4+rke2r1"))
	r := c.collect(t)
	var ep *domain.CertRecord
	for i := range r.Records {
		if r.Records[i].Type == domain.CertTypeAPIEndpointTLS {
			ep = &r.Records[i]
		}
	}
	if ep == nil || !ep.Verified || ep.NotAfter == nil || ep.Status != domain.CertStatusHealthy {
		t.Fatalf("expected verified healthy endpoint, got %+v (issues %+v)", ep, r.Issues)
	}
	if !strings.Contains(ep.Provenance, "certificate-authority-data") {
		t.Fatalf("provenance should name the trust source: %s", ep.Provenance)
	}
	if ep.EndpointKind != domain.EndpointAPIServer {
		t.Fatalf("endpoint signed by the cluster CA should be the API server, got %s", ep.EndpointKind)
	}
	if got := checkByID(r, "api-endpoint-tls").State; got != domain.CheckOK {
		t.Fatalf("endpoint check: %s", got)
	}
}

// 4b. A proxy path or a certificate outside the cluster CA is not the API server.
func TestAcceptanceProxyEndpointIsDistinguished(t *testing.T) {
	c := newTestCluster(t, rke2Nodes(1, "v1.30.4+rke2r1"))
	c.cfg.Host = c.srv.URL + "/k8s/clusters/c-m-abc"
	r := c.collect(t)
	if got := checkByID(r, "apiserver-serving").State; got == domain.CheckOK {
		t.Fatalf("API server certificate must not be inferred through a proxy: %+v", checkByID(r, "apiserver-serving"))
	}
	for _, rec := range r.Records {
		if rec.Type == domain.CertTypeAPIEndpointTLS && rec.EndpointKind != domain.EndpointProxy {
			t.Fatalf("expected proxy endpoint, got %s", rec.EndpointKind)
		}
	}
}

// 5. Stale pasted data does not count as coverage.
func TestAcceptanceStaleImportDoesNotCount(t *testing.T) {
	nodes := rke2Nodes(2, "v1.30.4+rke2r1")
	c := newTestCluster(t, nodes)
	old := time.Now().UTC().AddDate(0, 0, -(defaultImportFreshnessDays + 3))
	c.importRecords(nodes[0].Name, importedClient(nodes[0].Name, old, 200))
	c.importRecords(nodes[1].Name, importedClient(nodes[1].Name, time.Now().UTC(), 200))
	r := c.collect(t)
	if r.NodeCoverage.Checked != 1 || r.NodeCoverage.Stale != 1 {
		t.Fatalf("expected 1 checked and 1 stale, got %+v", r.NodeCoverage)
	}
	for _, n := range r.Nodes {
		if n.NodeName == nodes[0].Name {
			if n.Coverage != domain.NodeCoverageStale || n.KubeletClient == nil || n.KubeletClient.Status == domain.CertStatusHealthy {
				t.Fatalf("stale node: %+v", n)
			}
			if n.AccessState != domain.NodeAccessStaleImport {
				t.Fatalf("access state: %s", n.AccessState)
			}
		}
	}
	if r.Dimensions.Freshness.State != domain.DimensionIncomplete || r.Overall == domain.DimensionHealthy {
		t.Fatalf("stale data must keep the report from healthy: %s %+v", r.Overall, r.Dimensions)
	}
}

// 6. No pending CSRs is never evidence of successful rotation.
func TestAcceptanceNoCSRsIsNotRotationOK(t *testing.T) {
	nodes := namedNodes(2, "v1.31.2", nil)
	kubeadmCM := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: kubeSystem, Name: kubeadmConfigName}}
	c := newTestCluster(t, nodes, kubeadmCM)
	for _, n := range nodes {
		c.importRecords(n.Name, importedClient(n.Name, time.Now().UTC(), 300))
	}
	r := c.collect(t)
	if len(r.CSRs) != 0 {
		t.Fatalf("expected no CSRs, got %d", len(r.CSRs))
	}
	for _, n := range r.Nodes {
		if n.Rotation.State == domain.RotationOK {
			t.Fatalf("node %s: rotation must not be ok without evidence: %+v", n.NodeName, n.Rotation)
		}
		if n.Rotation.State != domain.RotationUnknown {
			t.Fatalf("node %s: expected unknown, got %+v", n.NodeName, n.Rotation)
		}
	}
	if got := checkByID(r, "csr-rotation").State; got != domain.CheckUnknown {
		t.Fatalf("csr-rotation check: %s", got)
	}
	if r.Dimensions.Rotation.State == domain.DimensionHealthy || r.Overall == domain.DimensionHealthy {
		t.Fatalf("rotation dimension: %+v overall %s", r.Dimensions.Rotation, r.Overall)
	}
}

// 6b. A recent issued kubelet CSR is positive evidence; an old pending one is not.
func TestRotationEvidence(t *testing.T) {
	now := time.Now().UTC()
	p := domain.CertProvider{Distribution: domain.KubeDistributionKubeadm}
	csr := func(state string, age time.Duration) domain.CSRRecord {
		return domain.CSRRecord{Name: state, NodeName: "n1", SignerName: csrSignerKubeletClient, State: state, CreatedAt: now.Add(-age)}
	}
	cases := []struct {
		csrs []domain.CSRRecord
		want domain.RotationState
	}{
		{nil, domain.RotationUnknown},
		{[]domain.CSRRecord{csr("issued", 10*time.Minute)}, domain.RotationOK},
		{[]domain.CSRRecord{csr("issued", 3*time.Hour)}, domain.RotationUnknown},
		{[]domain.CSRRecord{csr("pending", 5*time.Minute)}, domain.RotationInProgress},
		{[]domain.CSRRecord{csr("pending", 48*time.Hour)}, domain.RotationStalled},
		{[]domain.CSRRecord{csr("denied", time.Minute)}, domain.RotationFailing},
	}
	for i, c := range cases {
		got := RotationForNode(RotationInput{Provider: p, Node: "n1", CSRs: c.csrs, CSRsListed: true, Now: now})
		if got.State != c.want {
			t.Fatalf("case %d: got %+v want %s", i, got, c.want)
		}
	}
	inf := 0.0
	ttl := 1e6
	got := RotationForNode(RotationInput{Provider: p, Node: "n1", CSRsListed: true, Now: now, Metrics: &NodeMetrics{TTLSeconds: &ttl, RenewErrors: &inf}})
	if got.State != domain.RotationOK || got.Source != domain.CertSourceMetrics {
		t.Fatalf("metrics with zero errors and finite TTL: %+v", got)
	}
	got = RotationForNode(RotationInput{Provider: p, Node: "n1", CSRsListed: true, Now: now, Metrics: &NodeMetrics{RenewErrors: &inf}})
	if got.State != domain.RotationUnknown {
		t.Fatalf("missing TTL must stay unknown: %+v", got)
	}
}

// 7. One report shape for cloud and on-prem, with provider-specific checks.
func TestAcceptanceSharedShapeAcrossProviders(t *testing.T) {
	kubeadmCM := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: kubeSystem, Name: kubeadmConfigName}}
	clusters := map[domain.KubeDistribution]*testCluster{
		domain.KubeDistributionEKS:     newTestCluster(t, namedNodes(2, "v1.30.4-eks-a737599", nil)),
		domain.KubeDistributionAKS:     newTestCluster(t, namedNodes(2, "v1.30.4", map[string]string{"kubernetes.azure.com/cluster": "MC_x"})),
		domain.KubeDistributionRKE2:    newTestCluster(t, rke2Nodes(2, "v1.30.4+rke2r1")),
		domain.KubeDistributionKubeadm: newTestCluster(t, namedNodes(2, "v1.31.2", nil), kubeadmCM),
	}
	var ids []string
	for d, c := range clusters {
		r := c.collect(t)
		if r.Provider.Distribution != d {
			t.Fatalf("%s detected as %s", d, r.Provider.Distribution)
		}
		var got []string
		for _, ch := range r.Checks {
			got = append(got, ch.ID)
			if ch.State == "" {
				t.Fatalf("%s: check %s has no state", d, ch.ID)
			}
		}
		if ids == nil {
			ids = got
		} else if strings.Join(ids, ",") != strings.Join(got, ",") {
			t.Fatalf("%s: checks differ: %v vs %v", d, got, ids)
		}
		if r.Overall == "" || r.Dimensions.Expiry.State == "" || r.Dimensions.Rotation.State == "" {
			t.Fatalf("%s: missing normalized fields: %+v", d, r.Dimensions)
		}
		managed := d == domain.KubeDistributionEKS || d == domain.KubeDistributionAKS
		cp := checkByID(r, "control-plane-certs").State
		if managed != (cp == domain.CheckProviderManaged) {
			t.Fatalf("%s: control-plane-certs %s", d, cp)
		}
		if managed && r.Overall == domain.DimensionHealthy {
			t.Fatalf("%s: provider-managed certificates must not make the report healthy", d)
		}
		rancher := d == domain.KubeDistributionRKE2
		if got := checkByID(r, "csr-rotation").State; rancher != (got == domain.CheckNotApplicable) {
			t.Fatalf("%s: csr-rotation %s", d, got)
		}
		if got := checkByID(r, "rke2-expiration-events").State; rancher == (got == domain.CheckNotApplicable) {
			t.Fatalf("%s: rke2-expiration-events %s", d, got)
		}
	}
}

// 8. Collection is read-only: no create, update, delete or approve, and no
// node proxy, even with metrics configured.
func TestAcceptanceReadOnly(t *testing.T) {
	nodes := rke2Nodes(2, "v1.30.4+rke2r1")
	c := newTestCluster(t, nodes)
	if err := c.svc.SetSettings("c1", domain.CertHealthSettings{Prometheus: &domain.PrometheusRef{Namespace: "monitoring", Service: "prometheus", Port: "9090"}}); err != nil {
		t.Fatal(err)
	}
	c.collect(t)
	if len(c.cs.Actions()) == 0 {
		t.Fatal("no actions recorded")
	}
	for _, a := range c.cs.Actions() {
		verb := a.GetVerb()
		if verb != "get" && verb != "list" && verb != "watch" {
			t.Fatalf("non-read action %s %s/%s", verb, a.GetResource().Resource, a.GetSubresource())
		}
		if a.GetResource().Resource == "nodes" && a.GetSubresource() == "proxy" {
			t.Fatal("nodes/proxy must never be used")
		}
		if a.GetResource().Resource == "certificatesigningrequests" && a.GetSubresource() == "approval" {
			t.Fatal("CSRs must never be approved")
		}
	}
}

func TestKubeadmFullyCheckedCanBeHealthy(t *testing.T) {
	nodes := namedNodes(2, "v1.31.2", nil)
	now := time.Now().UTC()
	objs := []runtime.Object{
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: kubeSystem, Name: kubeadmConfigName}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: kubeSystem, Name: kubeletConfigName}, Data: map[string]string{"kubelet": "rotateCertificates: true\n"}},
		&rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "kubeadm:node-autoapprove-bootstrap"},
			RoleRef:    rbacv1.RoleRef{Name: "system:certificates.k8s.io:certificatesigningrequests:nodeclient"},
			Subjects:   []rbacv1.Subject{{Kind: rbacv1.GroupKind, Name: "system:bootstrappers:kubeadm:default-node-token"}},
		},
		&rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "kubeadm:node-autoapprove-certificate-rotation"},
			RoleRef:    rbacv1.RoleRef{Name: "system:certificates.k8s.io:certificatesigningrequests:selfnodeclient"},
			Subjects:   []rbacv1.Subject{{Kind: rbacv1.GroupKind, Name: "system:nodes"}},
		},
	}
	for _, n := range nodes {
		objs = append(objs, &certificatesv1.CertificateSigningRequest{
			ObjectMeta: metav1.ObjectMeta{Name: "csr-" + n.Name, CreationTimestamp: metav1.NewTime(now.Add(-10 * time.Minute))},
			Spec:       certificatesv1.CertificateSigningRequestSpec{SignerName: csrSignerKubeletClient, Username: "system:node:" + n.Name},
			Status:     certificatesv1.CertificateSigningRequestStatus{Certificate: []byte("x")},
		})
	}
	c := newTestCluster(t, nodes, objs...)
	for _, n := range nodes {
		c.importRecords(n.Name, importedClient(n.Name, now, 300))
	}
	cp := importedClient(nodes[0].Name, now, 300)
	cp.Type, cp.Name = domain.CertTypeKubeadmControlPlane, "apiserver"
	c.importRecords(nodes[0].Name, cp)

	r := c.collect(t)
	if r.Overall != domain.DimensionHealthy {
		t.Fatalf("expected healthy, got %s: %+v checks %+v", r.Overall, r.Dimensions, r.Checks)
	}
}

func TestDisplayNamesAreUniqueAndShort(t *testing.T) {
	got := DisplayNames([]string{"node-1.a.internal", "node-2.a.internal", "node-3.a.internal", "node-3.b.internal", "edge"})
	want := map[string]string{
		"node-1.a.internal": "node-1",
		"node-2.a.internal": "node-2",
		"node-3.a.internal": "node-3.a.internal",
		"node-3.b.internal": "node-3.b.internal",
		"edge":              "edge",
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s: got %q want %q", k, got[k], v)
		}
	}
}

func TestPrometheusVectorTreatsInfAndMissingAsUnknown(t *testing.T) {
	nodes := []corev1.Node{
		{ObjectMeta: metav1.ObjectMeta{Name: "a"}, Status: corev1.NodeStatus{Addresses: []corev1.NodeAddress{{Type: corev1.NodeInternalIP, Address: "10.0.0.1"}}}},
		{ObjectMeta: metav1.ObjectMeta{Name: "b"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "c"}},
	}
	query := func(_ context.Context, q string) ([]byte, error) {
		if strings.HasPrefix(q, "increase(") {
			return []byte(`{"status":"success","data":{"resultType":"vector","result":[
				{"metric":{"instance":"10.0.0.1:10250"},"value":[1700000000,"0"]},
				{"metric":{"node":"b"},"value":[1700000000,"NaN"]}]}}`), nil
		}
		return []byte(`{"status":"success","data":{"resultType":"vector","result":[
			{"metric":{"instance":"10.0.0.1:10250"},"value":[1700000000,"7776000"]},
			{"metric":{"node":"b"},"value":[1700000000,"+Inf"]}]}}`), nil
	}
	m, err := CollectKubeletMetrics(context.Background(), query, nodes)
	if err != nil {
		t.Fatal(err)
	}
	if m["a"] == nil || m["a"].TTLSeconds == nil || *m["a"].TTLSeconds != 7776000 || m["a"].RenewErrors == nil {
		t.Fatalf("node a: %+v", m["a"])
	}
	if m["b"] == nil || m["b"].TTLSeconds != nil || m["b"].RenewErrors != nil {
		t.Fatalf("+Inf and NaN must be unknown: %+v", m["b"])
	}
	if m["c"] != nil {
		t.Fatalf("missing series must not produce data: %+v", m["c"])
	}
	now := time.Unix(1700000000, 0).UTC()
	if rec := metricsRecord("b", m["b"], "c1", now, domain.DefaultCertThresholds()); rec != nil {
		t.Fatalf("no record from an infinite TTL, got %+v", rec)
	}
	rec := metricsRecord("a", m["a"], "c1", now, domain.DefaultCertThresholds())
	if rec == nil || rec.Source != domain.CertSourceMetrics || rec.Status != domain.CertStatusHealthy || *rec.DaysRemaining != 90 {
		t.Fatalf("metrics record: %+v", rec)
	}
}

func TestExpirationEventsBecomeNodeRecords(t *testing.T) {
	now := time.Now().UTC()
	exp := now.AddDate(0, 0, 80).Format(time.RFC3339)
	events := []corev1.Event{{
		ObjectMeta:     metav1.ObjectMeta{Name: "e1", Namespace: "default"},
		InvolvedObject: corev1.ObjectReference{Kind: "Node", Name: "node-1"},
		Reason:         ReasonCertificateExpirationWarning,
		Message:        "Node certificates require attention - restart rke2 on this node to trigger automatic rotation: agent/client-kubelet.crt: certificate system:node:node-1 will expire within 120 days at " + exp + ", agent/serving-kubelet.crt: certificate node-1 will expire within 120 days at " + exp,
		LastTimestamp:  metav1.NewTime(now.Add(-5 * time.Minute)),
	}}
	got := ExpirationEventsFrom(events)
	if len(got) != 1 || len(got[0].Files) != 2 {
		t.Fatalf("expected two certificate files from one event, got %+v", got)
	}
	recs := eventRecords(got[0], "c1", now, domain.DefaultCertThresholds())
	if len(recs) != 2 || recs[0].Source != domain.CertSourceEvent || recs[0].Freshness != domain.FreshnessFresh || recs[0].Node != "node-1" {
		t.Fatalf("event records: %+v", recs)
	}
	p := domain.CertProvider{Distribution: domain.KubeDistributionRKE2, RenewalWindowDays: 120}
	client := recs[0]
	rot := RotationForNode(RotationInput{Provider: p, Node: "node-1", Client: &client, Now: now})
	if rot.State != domain.RotationDue || rancherAdvisory(p, rot) == "" {
		t.Fatalf("expected renewal due with advisory, got %+v", rot)
	}

	stale := eventRecords(NodeExpirationEvent{Node: "node-1", Observed: now.Add(-48 * time.Hour), Files: got[0].Files}, "c1", now, domain.DefaultCertThresholds())
	if stale[0].Freshness != domain.FreshnessStale || stale[0].Status == domain.CertStatusHealthy {
		t.Fatalf("old event should be stale: %+v", stale[0])
	}
}
