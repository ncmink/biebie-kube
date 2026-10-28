package certhealth

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"biebie-kube/internal/domain"
)

func TestDetectNodeDistribution(t *testing.T) {
	cases := []struct {
		version string
		labels  map[string]string
		want    domain.KubeDistribution
	}{
		{"v1.35.5+rke2r2", nil, domain.KubeDistributionRKE2},
		{"v1.30.2+k3s1", nil, domain.KubeDistributionK3s},
		{"v1.29.3-eks-ae9a62a", nil, domain.KubeDistributionEKS},
		{"v1.29.4-gke.1043002", nil, domain.KubeDistributionGKE},
		{"v1.29.2", map[string]string{"kubernetes.azure.com/cluster": "MC_rg"}, domain.KubeDistributionAKS},
		{"v1.29.2", map[string]string{"eks.amazonaws.com/nodegroup": "ng-1"}, domain.KubeDistributionEKS},
		{"v1.31.2", map[string]string{"node-role.kubernetes.io/control-plane": ""}, domain.KubeDistributionUnknown},
	}
	for _, c := range cases {
		if got := DetectNodeDistribution(c.version, c.labels); got != c.want {
			t.Errorf("DetectNodeDistribution(%q, %v) = %s, want %s", c.version, c.labels, got, c.want)
		}
	}
}

func node(version string) corev1.Node {
	return corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "n"},
		Status:     corev1.NodeStatus{NodeInfo: corev1.NodeSystemInfo{KubeletVersion: version}},
	}
}

func TestDetectClusterDistribution(t *testing.T) {
	rke2 := []corev1.Node{node("v1.35.5+rke2r2"), node("v1.35.5+rke2r2"), node("v1.35.5")}
	if got := DetectClusterDistribution(rke2, false); got != domain.KubeDistributionRKE2 {
		t.Fatalf("expected rke2, got %s", got)
	}
	plain := []corev1.Node{node("v1.31.2")}
	if got := DetectClusterDistribution(plain, true); got != domain.KubeDistributionKubeadm {
		t.Fatalf("expected kubeadm from ConfigMap, got %s", got)
	}
	if got := DetectClusterDistribution(plain, false); got != domain.KubeDistributionUnknown {
		t.Fatalf("expected unknown, got %s", got)
	}
}

func TestCommandsForDistributionShowOnlyMatchingCommands(t *testing.T) {
	rke2 := CommandsForDistribution(domain.KubeDistributionRKE2)
	if len(rke2) != 1 || rke2[0].Command != "sudo rke2 certificate check --output table" {
		t.Fatalf("unexpected rke2 commands: %+v", rke2)
	}
	eks := CommandsForDistribution(domain.KubeDistributionEKS)
	if len(eks) != 1 || eks[0].ID != "kubelet-openssl" {
		t.Fatalf("managed clusters should only get the kubelet command: %+v", eks)
	}
	if len(CommandsForDistribution(domain.KubeDistributionUnknown)) < 4 {
		t.Fatal("unknown clusters should list every variant")
	}
}

func TestRenewalWindowForVersion(t *testing.T) {
	cases := []struct {
		version string
		want    int
	}{
		{"v1.25.16+rke2r1", 90},
		{"v1.26.12+rke2r1", 90},
		{"v1.26.13+rke2r1", 120},
		{"v1.27.9+k3s1", 90},
		{"v1.27.10+k3s1", 120},
		{"v1.28.6+rke2r1", 120},
		{"v1.29.0+rke2r1", 90},
		{"v1.29.1+rke2r1", 120},
		{"v1.31.4+rke2r1", 120},
	}
	for _, c := range cases {
		got, ok := RenewalWindowForVersion(c.version)
		if !ok || got != c.want {
			t.Fatalf("%s: got %d (%v), want %d", c.version, got, ok, c.want)
		}
	}
	if _, ok := RenewalWindowForVersion("garbage"); ok {
		t.Fatal("an unreadable version must not claim a window")
	}
}

func TestResolveProviderOverride(t *testing.T) {
	nodes := []corev1.Node{{Status: corev1.NodeStatus{NodeInfo: corev1.NodeSystemInfo{KubeletVersion: "v1.30.4"}}}}
	p := ResolveProvider(nodes, false, domain.KubeDistributionAKS)
	if p.Distribution != domain.KubeDistributionAKS || !p.Overridden || !p.ManagedControlPlane {
		t.Fatalf("override not applied: %+v", p)
	}
	p = ResolveProvider(rke2Nodes(4, "v1.30.4+rke2r1"), false, "")
	if p.Distribution != domain.KubeDistributionRKE2 || p.Overridden || p.RenewalWindowDays != 120 || len(p.Signals) == 0 {
		t.Fatalf("rke2 detection: %+v", p)
	}
}
