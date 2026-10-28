package certhealth

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"biebie-kube/internal/domain"
)

// DetectNodeDistribution infers the distribution from what the API reports for
// one node. kubeletVersion suffixes are the strongest signal; AKS ships a plain
// upstream version, so it is recognised by its node labels instead.
func DetectNodeDistribution(kubeletVersion string, labels map[string]string) domain.KubeDistribution {
	d, _ := detectNode(kubeletVersion, labels)
	return d
}

func detectNode(kubeletVersion string, labels map[string]string) (domain.KubeDistribution, string) {
	v := strings.ToLower(kubeletVersion)
	switch {
	case strings.Contains(v, "+rke2"):
		return domain.KubeDistributionRKE2, "kubelet " + kubeletVersion
	case strings.Contains(v, "+k3s"):
		return domain.KubeDistributionK3s, "kubelet " + kubeletVersion
	case strings.Contains(v, "-eks-"):
		return domain.KubeDistributionEKS, "kubelet " + kubeletVersion
	case strings.Contains(v, "-gke."):
		return domain.KubeDistributionGKE, "kubelet " + kubeletVersion
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, label := range keys {
		switch {
		case strings.HasPrefix(label, "kubernetes.azure.com/"):
			return domain.KubeDistributionAKS, "label " + label
		case strings.HasPrefix(label, "eks.amazonaws.com/"):
			return domain.KubeDistributionEKS, "label " + label
		case strings.HasPrefix(label, "cloud.google.com/gke-"):
			return domain.KubeDistributionGKE, "label " + label
		}
	}
	return domain.KubeDistributionUnknown, ""
}

// DetectClusterDistribution picks the distribution most nodes report. With no
// node signal, the kubeadm-config ConfigMap decides between kubeadm and unknown.
func DetectClusterDistribution(nodes []corev1.Node, kubeadm bool) domain.KubeDistribution {
	d, _ := detectCluster(nodes, kubeadm)
	return d
}

func detectCluster(nodes []corev1.Node, kubeadm bool) (domain.KubeDistribution, []string) {
	counts := make(map[domain.KubeDistribution]int)
	example := make(map[domain.KubeDistribution]string)
	for _, n := range nodes {
		d, why := detectNode(n.Status.NodeInfo.KubeletVersion, n.Labels)
		if d == domain.KubeDistributionUnknown {
			continue
		}
		counts[d]++
		if example[d] == "" {
			example[d] = why
		}
	}
	best := domain.KubeDistributionUnknown
	for d, c := range counts {
		if c > counts[best] || (c == counts[best] && d < best) {
			best = d
		}
	}
	var signals []string
	if best != domain.KubeDistributionUnknown {
		signals = append(signals, fmt.Sprintf("%d of %d nodes: %s", counts[best], len(nodes), example[best]))
		for d, c := range counts {
			if d != best {
				signals = append(signals, fmt.Sprintf("%d nodes also look like %s", c, d))
			}
		}
	}
	if kubeadm {
		signals = append(signals, "kube-system/kubeadm-config present")
		if best == domain.KubeDistributionUnknown {
			best = domain.KubeDistributionKubeadm
		}
	}
	if best == domain.KubeDistributionUnknown {
		signals = append(signals, "no distribution-specific kubelet version, node label or kubeadm-config found")
	}
	sort.Strings(signals[min(1, len(signals)):])
	return best, signals
}

// KnownDistribution reports whether d is a value the override accepts.
func KnownDistribution(d domain.KubeDistribution) bool {
	switch d {
	case domain.KubeDistributionKubeadm, domain.KubeDistributionRKE2, domain.KubeDistributionK3s,
		domain.KubeDistributionEKS, domain.KubeDistributionGKE, domain.KubeDistributionAKS,
		domain.KubeDistributionUnknown:
		return true
	}
	return false
}

// ResolveProvider combines detection with the operator's override.
func ResolveProvider(nodes []corev1.Node, kubeadm bool, override domain.KubeDistribution) domain.CertProvider {
	detected, signals := detectCluster(nodes, kubeadm)
	p := domain.CertProvider{Distribution: detected, Detected: detected, Signals: signals}
	if override != "" && override != domain.KubeDistributionUnknown && KnownDistribution(override) {
		p.Distribution = override
		p.Overridden = override != detected
	}
	p.ManagedControlPlane = ManagedControlPlane(p.Distribution)
	if p.Distribution == domain.KubeDistributionRKE2 || p.Distribution == domain.KubeDistributionK3s {
		p.RenewalWindowDays, p.RenewalWindowNote = renewalWindow(p.Distribution, nodes)
	}
	return p
}

// ManagedControlPlane reports distributions whose control plane certificates
// belong to the cloud provider and cannot be inspected from a node.
func ManagedControlPlane(d domain.KubeDistribution) bool {
	switch d {
	case domain.KubeDistributionEKS, domain.KubeDistributionGKE, domain.KubeDistributionAKS:
		return true
	}
	return false
}

// UsesCSRKubeletRotation reports whether kubelet client certificates rotate
// through certificates.k8s.io CSRs. RKE2 and k3s supervisors issue kubelet
// certificates themselves, so CSR state says nothing about them.
func UsesCSRKubeletRotation(d domain.KubeDistribution) bool {
	switch d {
	case domain.KubeDistributionRKE2, domain.KubeDistributionK3s:
		return false
	}
	return true
}

var rancherVersion = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

// renewalWindowMinPatch lists, per minor, the first RKE2/k3s release that
// renews certificates within 120 days of expiry on startup (Feb 2024
// releases). Earlier releases renew within 90 days; minors newer than the
// last entry always use 120.
var renewalWindowMinPatch = map[int]int{26: 13, 27: 10, 28: 6, 29: 1}

const (
	renewalWindowNew = 120
	renewalWindowOld = 90
)

// RenewalWindowForVersion returns the renew-on-start window for one RKE2/k3s
// kubelet version, and false when the version cannot be read.
func RenewalWindowForVersion(version string) (int, bool) {
	m := rancherVersion.FindStringSubmatch(version)
	if m == nil {
		return renewalWindowOld, false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch, _ := strconv.Atoi(m[3])
	if major != 1 {
		return renewalWindowNew, true
	}
	if minor > 29 {
		return renewalWindowNew, true
	}
	if want, ok := renewalWindowMinPatch[minor]; ok && patch >= want {
		return renewalWindowNew, true
	}
	return renewalWindowOld, true
}

// renewalWindow uses the oldest node, because that is the node whose
// certificates renew latest.
func renewalWindow(d domain.KubeDistribution, nodes []corev1.Node) (int, string) {
	window := 0
	oldest := ""
	for _, n := range nodes {
		v := n.Status.NodeInfo.KubeletVersion
		w, ok := RenewalWindowForVersion(v)
		if !ok {
			continue
		}
		if window == 0 || w < window {
			window, oldest = w, v
		}
	}
	name := "rke2"
	if d == domain.KubeDistributionK3s {
		name = "k3s"
	}
	if window == 0 {
		return renewalWindowOld, fmt.Sprintf("%s version unknown; assuming certificates renew within %d days of expiry when %s restarts", name, renewalWindowOld, name)
	}
	return window, fmt.Sprintf("%s %s renews certificates within %d days of expiry each time %s starts", name, oldest, window, name)
}

func kubeadmKubeletCommand() domain.CertCommand {
	return domain.CertCommand{
		ID:      "kubelet-openssl",
		Title:   "Kubelet client cert",
		Scope:   "every node",
		Command: OpenSSLKubeletClientCommand(KubeletClientCertPathKubeadm),
	}
}

// CommandsForDistribution lists only the commands that apply to a distribution.
// Unknown clusters get every variant so the operator can still pick one.
func CommandsForDistribution(d domain.KubeDistribution) []domain.CertCommand {
	switch d {
	case domain.KubeDistributionKubeadm:
		return []domain.CertCommand{
			kubeadmKubeletCommand(),
			{
				ID:      "kubeadm-check",
				Title:   "Control plane certs",
				Scope:   "each control-plane node",
				Command: "sudo kubeadm certs check-expiration",
				Note:    "apiserver, etcd and CA certs. Does not include the kubelet client cert, which is checked separately.",
			},
		}
	case domain.KubeDistributionRKE2:
		return []domain.CertCommand{{
			ID:      "rke2-check",
			Title:   "RKE2 certificate check",
			Scope:   "every node",
			Command: "sudo rke2 certificate check --output table",
			Note:    "Covers the kubelet client cert and, on servers, control plane and etcd certs. Older RKE2 without --output: drop the flag.",
		}}
	case domain.KubeDistributionK3s:
		return []domain.CertCommand{{
			ID:      "k3s-check",
			Title:   "k3s certificate check",
			Scope:   "every node",
			Command: "sudo k3s certificate check --output table",
			Note:    "Covers the kubelet client cert and, on servers, control plane certs. Older k3s without this command: " + OpenSSLKubeletClientCommand(KubeletClientCertPathK3s),
		}}
	case domain.KubeDistributionEKS, domain.KubeDistributionGKE, domain.KubeDistributionAKS:
		cmd := kubeadmKubeletCommand()
		cmd.Note = "Control plane certs are managed by the cloud provider. Nodes are often replaced, so pasted data goes stale quickly; Prometheus kubelet metrics cover nodes without a paste."
		return []domain.CertCommand{cmd}
	}
	return []domain.CertCommand{
		kubeadmKubeletCommand(),
		{ID: "kubeadm-check", Title: "kubeadm control plane", Scope: "each control-plane node", Command: "sudo kubeadm certs check-expiration"},
		{ID: "rke2-check", Title: "RKE2", Scope: "every node", Command: "sudo rke2 certificate check --output table"},
		{ID: "k3s-check", Title: "k3s", Scope: "every node", Command: "sudo k3s certificate check --output table"},
	}
}
