package certhealth

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"biebie-kube/internal/domain"
)

const extensionAuthConfigName = "extension-apiserver-authentication"

// collectClusterCA reads the public cluster CA every pod receives. It returns
// one record per certificate in the bundle (a bundle holds two during CA
// rotation) and the pool, which later classifies the API endpoint.
func collectClusterCA(ctx context.Context, cs kubernetes.Interface, clusterID string, now time.Time, thresholds domain.CertThresholds) ([]domain.CertRecord, *x509.CertPool, *domain.IncidentIssue) {
	cm, err := cs.CoreV1().ConfigMaps(kubeSystem).Get(ctx, kubeRootCAConfigName, metav1.GetOptions{})
	if err != nil {
		return nil, nil, &domain.IncidentIssue{
			Scope:   "cluster-ca",
			Code:    issueCode(err),
			Message: fmt.Sprintf("could not read %s/%s ConfigMap: %v", kubeSystem, kubeRootCAConfigName, err),
		}
	}
	certs, err := parsePEMCerts(cm.Data["ca.crt"])
	if err != nil {
		return nil, nil, &domain.IncidentIssue{Scope: "cluster-ca", Code: "parse", Message: fmt.Sprintf("%s ca.crt: %v", kubeRootCAConfigName, err)}
	}
	pool := x509.NewCertPool()
	var out []domain.CertRecord
	for _, c := range certs {
		pool.AddCert(c)
		out = append(out, caRecord(c, clusterID, domain.CertTypeClusterCAPublic, "ca.crt",
			fmt.Sprintf("ConfigMap %s/%s key ca.crt", kubeSystem, kubeRootCAConfigName), now, thresholds))
	}
	return out, pool, nil
}

// collectCABundles reads the client and front-proxy CA bundles the API server
// publishes. They are public and need only ConfigMap get in kube-system;
// managed providers may not publish them, which is not an error.
func collectCABundles(ctx context.Context, cs kubernetes.Interface, clusterID string, now time.Time, thresholds domain.CertThresholds) ([]domain.CertRecord, bool, *domain.IncidentIssue) {
	cm, err := cs.CoreV1().ConfigMaps(kubeSystem).Get(ctx, extensionAuthConfigName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, false, nil
		}
		return nil, false, &domain.IncidentIssue{
			Scope:   "ca-bundles",
			Code:    issueCode(err),
			Message: fmt.Sprintf("could not read %s/%s ConfigMap: %v", kubeSystem, extensionAuthConfigName, err),
		}
	}
	keys := make([]string, 0, len(cm.Data))
	for k := range cm.Data {
		if strings.HasSuffix(k, "-ca-file") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	seen := map[string]bool{}
	var out []domain.CertRecord
	for _, key := range keys {
		certs, err := parsePEMCerts(cm.Data[key])
		if err != nil {
			continue
		}
		for _, c := range certs {
			id := string(c.Raw)
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, caRecord(c, clusterID, domain.CertTypeCABundle, key,
				fmt.Sprintf("ConfigMap %s/%s key %s", kubeSystem, extensionAuthConfigName, key), now, thresholds))
		}
	}
	return out, true, nil
}

func caRecord(c *x509.Certificate, clusterID string, typ domain.CertType, name, provenance string, now time.Time, thresholds domain.CertThresholds) domain.CertRecord {
	notBefore := c.NotBefore.UTC()
	notAfter := c.NotAfter.UTC()
	rec := domain.CertRecord{
		ClusterID:   clusterID,
		Type:        typ,
		Name:        name,
		Subject:     c.Subject.String(),
		Issuer:      c.Issuer.String(),
		NotBefore:   &notBefore,
		NotAfter:    &notAfter,
		Source:      domain.CertSourceAPI,
		Provenance:  provenance,
		CollectedAt: now,
		Freshness:   domain.FreshnessFresh,
		Verified:    true,
	}
	ApplyStatus(&rec, now, thresholds)
	return rec
}

func tlsEndpoint(cfg *rest.Config) (hostPort, serverName string, err error) {
	if cfg == nil {
		return "", "", fmt.Errorf("no REST config")
	}
	u, err := url.Parse(cfg.Host)
	if err != nil {
		return "", "", err
	}
	host := u.Host
	if u.Port() == "" {
		if u.Scheme == "http" {
			host += ":80"
		} else {
			host += ":443"
		}
	}
	serverName = cfg.TLSClientConfig.ServerName
	if serverName == "" {
		serverName = u.Hostname()
	}
	return host, serverName, nil
}

func parsePEMCert(pemData string) (*x509.Certificate, error) {
	certs, err := parsePEMCerts(pemData)
	if err != nil {
		return nil, err
	}
	return certs[0], nil
}

func parsePEMCerts(pemData string) ([]*x509.Certificate, error) {
	rest := []byte(pemData)
	var out []*x509.Certificate
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no PEM certificate found")
	}
	return out, nil
}

func issueCode(err error) string {
	switch {
	case apierrors.IsForbidden(err):
		return "forbidden"
	case apierrors.IsUnauthorized(err):
		return "unauthorized"
	case apierrors.IsNotFound(err):
		return "not_found"
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "forbidden") {
		return "forbidden"
	}
	if strings.Contains(msg, "unauthorized") {
		return "unauthorized"
	}
	return "unavailable"
}
