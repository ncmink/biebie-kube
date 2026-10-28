package certhealth

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"

	"biebie-kube/internal/domain"
)

const (
	metricClientTTL         = "kubelet_certificate_manager_client_ttl_seconds"
	metricClientRenewErrors = "kubelet_certificate_manager_client_expiration_renew_errors"
	// renewErrorWindow is the lookback for renewal errors; a counter's raw
	// value only says errors happened at some point since kubelet started.
	renewErrorWindow = "24h"
)

// promQuery runs one instant query and returns the raw response body.
type promQuery func(ctx context.Context, query string) ([]byte, error)

// serviceProxyQuery reaches Prometheus through the API server's service
// proxy, so it needs services/proxy on that one service and nothing on nodes.
func serviceProxyQuery(cs kubernetes.Interface, ref domain.PrometheusRef) promQuery {
	scheme := ref.Scheme
	if scheme == "" {
		scheme = "http"
	}
	return func(ctx context.Context, query string) ([]byte, error) {
		resp := cs.CoreV1().Services(ref.Namespace).
			ProxyGet(scheme, ref.Service, ref.Port, "api/v1/query", map[string]string{"query": query})
		if resp == nil {
			return nil, fmt.Errorf("no response from service %s/%s", ref.Namespace, ref.Service)
		}
		return resp.DoRaw(ctx)
	}
}

// NodeMetrics is what Prometheus says about one node's kubelet certificates.
// Nil fields mean the series was missing or not a finite number.
type NodeMetrics struct {
	TTLSeconds  *float64
	RenewErrors *float64
	SampledAt   time.Time
}

type promResponse struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Metric map[string]string `json:"metric"`
			Value  [2]interface{}    `json:"value"`
		} `json:"result"`
	} `json:"data"`
}

type promSample struct {
	labels map[string]string
	value  *float64
	at     time.Time
}

// parsePromVector reads an instant-vector response. Values that are not
// finite (+Inf is what kubelet reports for an unusable certificate) come back
// with a nil value so they cannot be mistaken for a measurement.
func parsePromVector(body []byte) ([]promSample, error) {
	var resp promResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("Prometheus response is not JSON: %w", err)
	}
	if resp.Status != "success" {
		return nil, fmt.Errorf("Prometheus query failed: %s", resp.Error)
	}
	out := make([]promSample, 0, len(resp.Data.Result))
	for _, r := range resp.Data.Result {
		s := promSample{labels: r.Metric}
		if ts, ok := r.Value[0].(float64); ok {
			sec, frac := math.Modf(ts)
			s.at = time.Unix(int64(sec), int64(frac*1e9)).UTC()
		}
		if raw, ok := r.Value[1].(string); ok {
			if v, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsInf(v, 0) && !math.IsNaN(v) {
				s.value = &v
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// nodeIndex maps the names and addresses Prometheus labels use to node names.
func nodeIndex(nodes []corev1.Node) map[string]string {
	idx := map[string]string{}
	for _, n := range nodes {
		idx[strings.ToLower(n.Name)] = n.Name
		for _, a := range n.Status.Addresses {
			idx[strings.ToLower(a.Address)] = n.Name
		}
	}
	return idx
}

func sampleNode(labels map[string]string, idx map[string]string) string {
	for _, key := range []string{"node", "kubernetes_io_hostname", "hostname", "instance"} {
		v := strings.ToLower(labels[key])
		if v == "" {
			continue
		}
		if host, _, err := net.SplitHostPort(v); err == nil {
			v = host
		}
		if name, ok := idx[v]; ok {
			return name
		}
		if short, _, ok := strings.Cut(v, "."); ok {
			if name, ok := idx[short]; ok {
				return name
			}
		}
	}
	return ""
}

// CollectKubeletMetrics queries kubelet certificate TTL and renewal errors.
// Only nodes with a series appear in the result; every other node stays
// unknown rather than healthy.
func CollectKubeletMetrics(ctx context.Context, query promQuery, nodes []corev1.Node) (map[string]*NodeMetrics, error) {
	idx := nodeIndex(nodes)
	out := map[string]*NodeMetrics{}
	get := func(name string) *NodeMetrics {
		if out[name] == nil {
			out[name] = &NodeMetrics{}
		}
		return out[name]
	}

	body, err := query(ctx, metricClientTTL)
	if err != nil {
		return nil, err
	}
	ttl, err := parsePromVector(body)
	if err != nil {
		return nil, err
	}
	for _, s := range ttl {
		if name := sampleNode(s.labels, idx); name != "" {
			m := get(name)
			m.SampledAt = s.at
			if s.value != nil && (m.TTLSeconds == nil || *s.value < *m.TTLSeconds) {
				m.TTLSeconds = s.value
			}
		}
	}

	body, err = query(ctx, fmt.Sprintf("increase(%s[%s])", metricClientRenewErrors, renewErrorWindow))
	if err != nil {
		return out, nil
	}
	errs, err := parsePromVector(body)
	if err != nil {
		return out, nil
	}
	for _, s := range errs {
		if name := sampleNode(s.labels, idx); name != "" && s.value != nil {
			m := get(name)
			if m.SampledAt.IsZero() {
				m.SampledAt = s.at
			}
			if m.RenewErrors == nil || *s.value > *m.RenewErrors {
				m.RenewErrors = s.value
			}
		}
	}
	return out, nil
}

// metricsRecord builds a kubelet client record from a finite TTL sample.
func metricsRecord(node string, m *NodeMetrics, clusterID string, now time.Time, thresholds domain.CertThresholds) *domain.CertRecord {
	if m == nil || m.TTLSeconds == nil {
		return nil
	}
	at := m.SampledAt
	if at.IsZero() {
		at = now
	}
	notAfter := at.Add(time.Duration(*m.TTLSeconds * float64(time.Second))).UTC()
	rec := &domain.CertRecord{
		ClusterID:   clusterID,
		Node:        node,
		Type:        domain.CertTypeKubeletClient,
		Name:        "kubelet client (metrics)",
		NotAfter:    &notAfter,
		Source:      domain.CertSourceMetrics,
		Provenance:  "Prometheus " + metricClientTTL,
		CollectedAt: at,
		Freshness:   domain.FreshnessFresh,
	}
	if now.Sub(at) > eventFreshness {
		rec.Freshness = domain.FreshnessStale
	}
	ApplyStatus(rec, now, thresholds)
	if rec.Freshness == domain.FreshnessStale {
		markStale(rec, "the metric sample is older than a day")
	}
	return rec
}
