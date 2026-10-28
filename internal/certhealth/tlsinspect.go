package certhealth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"k8s.io/client-go/rest"

	"biebie-kube/internal/domain"
)

const tlsDialTimeout = 10 * time.Second

// apiServerSANs are names every in-cluster API server certificate carries. A
// TLS terminator in front of the API server presents its own certificate,
// which does not.
var apiServerSANs = []string{"kubernetes", "kubernetes.default", "kubernetes.default.svc"}

// trustSource is the CA material a handshake is verified against.
type trustSource struct {
	pool        *x509.CertPool
	description string
}

// endpointTrust picks the same CA the kubeconfig gives client-go: inline
// certificate-authority-data first, then the certificate-authority file, then
// the system trust store when the kubeconfig names none.
func endpointTrust(cfg *rest.Config) (trustSource, *domain.IncidentIssue) {
	tc := cfg.TLSClientConfig
	switch {
	case len(tc.CAData) > 0:
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(tc.CAData) {
			return trustSource{}, &domain.IncidentIssue{
				Scope:   "apiserver-tls",
				Code:    "ca_invalid",
				Message: "kubeconfig certificate-authority-data contains no PEM certificate, so the API endpoint cannot be verified. Fix the kubeconfig CA; Biebie Kube does not skip verification.",
			}
		}
		return trustSource{pool: pool, description: "kubeconfig certificate-authority-data"}, nil
	case tc.CAFile != "":
		data, err := os.ReadFile(tc.CAFile)
		if err != nil {
			return trustSource{}, &domain.IncidentIssue{
				Scope:   "apiserver-tls",
				Code:    "ca_file_unreadable",
				Message: fmt.Sprintf("could not read kubeconfig certificate-authority file %s: %v", tc.CAFile, err),
			}
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(data) {
			return trustSource{}, &domain.IncidentIssue{
				Scope:   "apiserver-tls",
				Code:    "ca_invalid",
				Message: fmt.Sprintf("kubeconfig certificate-authority file %s contains no PEM certificate", tc.CAFile),
			}
		}
		return trustSource{pool: pool, description: "kubeconfig certificate-authority file " + tc.CAFile}, nil
	}
	return trustSource{description: "the system trust store (kubeconfig names no certificate-authority)"}, nil
}

// InspectAPIEndpoint performs a verified TLS handshake with the kubeconfig
// server and reports the presented certificate. Verification is never turned
// off: a failure is reported as an issue, and the record (when a certificate
// was presented) stays unverified and never healthy.
func InspectAPIEndpoint(ctx context.Context, cfg *rest.Config, clusterCA *x509.CertPool, clusterID string, now time.Time, thresholds domain.CertThresholds) (*domain.CertRecord, *domain.IncidentIssue) {
	if cfg == nil {
		return nil, &domain.IncidentIssue{Scope: "apiserver-tls", Code: "config", Message: "no REST config"}
	}
	u, err := url.Parse(cfg.Host)
	if err != nil {
		return nil, &domain.IncidentIssue{Scope: "apiserver-tls", Code: "config", Message: err.Error()}
	}
	if u.Scheme == "http" {
		return nil, &domain.IncidentIssue{Scope: "apiserver-tls", Code: "plaintext", Message: "the kubeconfig server URL is http://, so there is no TLS certificate to inspect"}
	}
	hostPort, serverName, err := tlsEndpoint(cfg)
	if err != nil {
		return nil, &domain.IncidentIssue{Scope: "apiserver-tls", Code: "config", Message: err.Error()}
	}
	trust, issue := endpointTrust(cfg)
	if issue != nil {
		return nil, issue
	}

	dialCtx, cancel := context.WithTimeout(ctx, tlsDialTimeout)
	defer cancel()
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: tlsDialTimeout},
		Config: &tls.Config{
			ServerName: serverName,
			RootCAs:    trust.pool,
			MinVersion: tls.VersionTLS12,
		},
	}
	conn, err := dialer.DialContext(dialCtx, "tcp", hostPort)
	if err != nil {
		return failedHandshake(err, cfg, u, hostPort, serverName, trust, clusterCA, clusterID, now, thresholds)
	}
	defer conn.Close()

	state := conn.(*tls.Conn).ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return nil, &domain.IncidentIssue{Scope: "apiserver-tls", Code: "empty", Message: "the API endpoint presented no certificate"}
	}
	leaf := state.PeerCertificates[0]
	chain := state.PeerCertificates
	if len(state.VerifiedChains) > 0 {
		chain = state.VerifiedChains[0]
	}
	rec := endpointRecord(leaf, chain, u, clusterCA, clusterID, now, thresholds)
	rec.Verified = true
	rec.Provenance = fmt.Sprintf("TLS handshake to %s (server name %s), verified against %s with hostname check", hostPort, serverName, trust.description)
	if cfg.TLSClientConfig.Insecure {
		rec.Reason = "the kubeconfig sets insecure-skip-tls-verify; Biebie Kube verified the endpoint anyway"
	}
	ApplyStatus(rec, now, thresholds)
	return rec, nil
}

func endpointRecord(leaf *x509.Certificate, chain []*x509.Certificate, u *url.URL, clusterCA *x509.CertPool, clusterID string, now time.Time, thresholds domain.CertThresholds) *domain.CertRecord {
	notBefore := leaf.NotBefore.UTC()
	notAfter := leaf.NotAfter.UTC()
	rec := &domain.CertRecord{
		ClusterID:   clusterID,
		Type:        domain.CertTypeAPIEndpointTLS,
		Name:        u.Host,
		Subject:     leaf.Subject.String(),
		Issuer:      leaf.Issuer.String(),
		DNSNames:    leaf.DNSNames,
		NotBefore:   &notBefore,
		NotAfter:    &notAfter,
		Source:      domain.CertSourceObserved,
		CollectedAt: now,
		Freshness:   domain.FreshnessFresh,
	}
	for _, c := range chain[1:] {
		na := c.NotAfter.UTC()
		st, days := EvaluateExpiry(&na, now, thresholds)
		rec.Chain = append(rec.Chain, domain.CertChainEntry{Subject: c.Subject.String(), NotAfter: &na, DaysRemaining: days, Status: st})
	}
	rec.EndpointKind = ClassifyEndpoint(leaf, chain, u, clusterCA)
	if rec.EndpointKind == domain.EndpointProxy {
		rec.Reason = "TLS is terminated before the API server (load balancer or proxy). This is the proxy's certificate; the API server's own certificates are not observed from here."
	}
	return rec
}

// ClassifyEndpoint decides whether the presented certificate belongs to the
// API server or to something terminating TLS in front of it.
func ClassifyEndpoint(leaf *x509.Certificate, chain []*x509.Certificate, u *url.URL, clusterCA *x509.CertPool) domain.EndpointKind {
	// Rancher and similar proxies serve clusters under a path.
	if p := strings.Trim(u.Path, "/"); p != "" {
		return domain.EndpointProxy
	}
	if clusterCA != nil {
		inter := x509.NewCertPool()
		for _, c := range chain[1:] {
			inter.AddCert(c)
		}
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: clusterCA, Intermediates: inter, CurrentTime: leaf.NotBefore.Add(time.Second)}); err == nil {
			return domain.EndpointAPIServer
		}
	}
	for _, name := range leaf.DNSNames {
		for _, want := range apiServerSANs {
			if strings.EqualFold(name, want) || strings.HasPrefix(strings.ToLower(name), want+".") {
				return domain.EndpointAPIServer
			}
		}
	}
	if clusterCA != nil {
		return domain.EndpointProxy
	}
	return domain.EndpointUnknown
}

func failedHandshake(err error, cfg *rest.Config, u *url.URL, hostPort, serverName string, trust trustSource, clusterCA *x509.CertPool, clusterID string, now time.Time, thresholds domain.CertThresholds) (*domain.CertRecord, *domain.IncidentIssue) {
	issue := &domain.IncidentIssue{Scope: "apiserver-tls"}
	insecureNote := ""
	if cfg.TLSClientConfig.Insecure {
		insecureNote = " The kubeconfig sets insecure-skip-tls-verify, which is why kubectl connects while this verified check fails."
	}

	var verr *tls.CertificateVerificationError
	if !errors.As(err, &verr) || len(verr.UnverifiedCertificates) == 0 {
		issue.Code = "unreachable"
		issue.Message = fmt.Sprintf("could not complete a TLS handshake with %s: %v. If the cluster is reached through an HTTP proxy or a tunnel that is down, the endpoint certificate cannot be observed.", hostPort, err)
		return nil, issue
	}

	leaf := verr.UnverifiedCertificates[0]
	rec := endpointRecord(leaf, verr.UnverifiedCertificates, u, clusterCA, clusterID, now, thresholds)
	rec.Verified = false
	rec.Provenance = fmt.Sprintf("TLS handshake to %s (server name %s); verification against %s failed", hostPort, serverName, trust.description)
	presented := fmt.Sprintf("presented certificate subject %q issued by %q", leaf.Subject.String(), leaf.Issuer.String())

	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(verr.Err, &unknownAuthority):
		issue.Code = "unknown_authority"
		issue.Message = fmt.Sprintf(
			"API endpoint %s is signed by an authority not in %s (%s).%s "+
				"Next steps: compare the issuer with the CA in the kubeconfig; if a load balancer or proxy terminates TLS, add its CA to certificate-authority-data or point the kubeconfig at the API server directly. Biebie Kube will not skip verification.",
			hostPort, trust.description, presented, insecureNote)
	case errors.As(verr.Err, &hostname):
		issue.Code = "hostname_mismatch"
		issue.Message = fmt.Sprintf(
			"API endpoint certificate is not valid for %q (valid for: %s; %s).%s "+
				"Next steps: set tls-server-name in the kubeconfig to a name the certificate covers, or use a server URL that matches it.",
			serverName, strings.Join(certNames(leaf), ", "), presented, insecureNote)
	case errors.As(verr.Err, &invalid) && invalid.Reason == x509.Expired:
		issue.Code = "expired"
		issue.Message = fmt.Sprintf("API endpoint certificate expired on %s (%s).", leaf.NotAfter.UTC().Format(time.RFC3339), presented)
	default:
		issue.Code = "verification_failed"
		issue.Message = fmt.Sprintf("API endpoint certificate failed verification: %v (%s).%s", verr.Err, presented, insecureNote)
	}
	rec.Reason = issue.Message

	// An unverified certificate can still prove an outage (it has expired),
	// but it can never prove health.
	st, days := EvaluateExpiry(rec.NotAfter, now, thresholds)
	if st == domain.CertStatusExpired {
		rec.Status, rec.DaysRemaining = st, days
	} else {
		rec.Status = domain.CertStatusUnknown
	}
	return rec, issue
}

func certNames(c *x509.Certificate) []string {
	names := append([]string{}, c.DNSNames...)
	for _, ip := range c.IPAddresses {
		names = append(names, ip.String())
	}
	if len(names) == 0 && c.Subject.CommonName != "" {
		names = append(names, "CN "+c.Subject.CommonName)
	}
	return names
}
