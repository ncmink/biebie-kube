package certhealth

import (
	"context"
	"fmt"
	"strings"
	"time"

	certificatesv1 "k8s.io/api/certificates/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/duration"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/yaml"

	"biebie-kube/internal/domain"
)

const (
	kubeSystem           = "kube-system"
	kubeadmConfigName    = "kubeadm-config"
	kubeletConfigName    = "kubelet-config"
	kubeRootCAConfigName = "kube-root-ca.crt"

	csrSignerKubeletClient = "kubernetes.io/kube-apiserver-client-kubelet"
)

func collectCSRs(ctx context.Context, cs kubernetes.Interface, now time.Time) ([]domain.CSRRecord, *domain.IncidentIssue) {
	list, err := cs.CertificatesV1().CertificateSigningRequests().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, &domain.IncidentIssue{
			Scope:   "csr",
			Code:    issueCode(err),
			Message: fmt.Sprintf("could not list certificate signing requests: %v", err),
		}
	}
	out := make([]domain.CSRRecord, 0, len(list.Items))
	for _, csr := range list.Items {
		out = append(out, mapCSR(csr, now))
	}
	return out, nil
}

func mapCSR(csr certificatesv1.CertificateSigningRequest, now time.Time) domain.CSRRecord {
	rec := domain.CSRRecord{
		Name:       csr.Name,
		SignerName: csr.Spec.SignerName,
		Requestor:  csr.Spec.Username,
		Groups:     csr.Spec.Groups,
		State:      csrState(csr),
		CreatedAt:  csr.CreationTimestamp.Time,
		Age:        duration.HumanDuration(now.Sub(csr.CreationTimestamp.Time)),
		Usages:     usageNames(csr.Spec.Usages),
		NodeName:   nodeFromCSR(csr),
	}
	for _, c := range csr.Status.Conditions {
		if c.Type == certificatesv1.CertificateDenied || c.Type == certificatesv1.CertificateFailed {
			rec.ConditionReason = c.Reason
		}
	}
	return rec
}

func usageNames(usages []certificatesv1.KeyUsage) []string {
	out := make([]string, 0, len(usages))
	for _, u := range usages {
		out = append(out, string(u))
	}
	return out
}

func csrState(csr certificatesv1.CertificateSigningRequest) string {
	for _, c := range csr.Status.Conditions {
		switch c.Type {
		case certificatesv1.CertificateDenied:
			return "denied"
		case certificatesv1.CertificateFailed:
			return "failed"
		}
	}
	if len(csr.Status.Certificate) > 0 {
		return "issued"
	}
	for _, c := range csr.Status.Conditions {
		if c.Type == certificatesv1.CertificateApproved {
			return "approved"
		}
	}
	return "pending"
}

func nodeFromCSR(csr certificatesv1.CertificateSigningRequest) string {
	if strings.HasPrefix(csr.Spec.Username, "system:node:") {
		return strings.TrimPrefix(csr.Spec.Username, "system:node:")
	}
	return ""
}

func isKubeadmCluster(ctx context.Context, cs kubernetes.Interface) (bool, error) {
	_, err := cs.CoreV1().ConfigMaps(kubeSystem).Get(ctx, kubeadmConfigName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// collectRotationBindings checks the kubeadm auto-approve bindings. Other
// distributions approve kubelet certificates differently, so the check is
// skipped with the reason rather than reported missing.
func collectRotationBindings(ctx context.Context, cs kubernetes.Interface, provider domain.CertProvider, kubeadm bool) ([]domain.RotationBinding, *domain.IncidentIssue) {
	skip := func(reason string) []domain.RotationBinding {
		return []domain.RotationBinding{{
			ClusterRoleBinding: "kubeadm:node-autoapprove-certificate-rotation",
			Skipped:            true,
			SkipReason:         reason,
		}}
	}
	switch provider.Distribution {
	case domain.KubeDistributionRKE2, domain.KubeDistributionK3s:
		return skip(fmt.Sprintf("%s issues kubelet certificates from its supervisor, not through CSR approval", provider.Distribution)), nil
	case domain.KubeDistributionEKS, domain.KubeDistributionAKS, domain.KubeDistributionGKE:
		return skip("kubelet CSR approval is managed by the cloud provider"), nil
	}
	if !kubeadm {
		return skip("not a kubeadm cluster (no kubeadm-config ConfigMap)"), nil
	}
	specs := []struct {
		crb           string
		cr            string
		expectedGroup string
	}{
		{"kubeadm:node-autoapprove-bootstrap", "system:certificates.k8s.io:certificatesigningrequests:nodeclient", "system:bootstrappers:kubeadm:default-node-token"},
		{"kubeadm:node-autoapprove-certificate-rotation", "system:certificates.k8s.io:certificatesigningrequests:selfnodeclient", "system:nodes"},
	}
	var out []domain.RotationBinding
	for _, spec := range specs {
		binding := domain.RotationBinding{ClusterRole: spec.cr, ClusterRoleBinding: spec.crb}
		crb, err := cs.RbacV1().ClusterRoleBindings().Get(ctx, spec.crb, metav1.GetOptions{})
		if err != nil {
			if apierrors.IsForbidden(err) {
				return nil, &domain.IncidentIssue{Scope: "rbac", Code: "forbidden", Message: fmt.Sprintf("could not read ClusterRoleBinding %s: %v", spec.crb, err)}
			}
			binding.Detail = err.Error()
			out = append(out, binding)
			continue
		}
		binding.Present = true
		for _, sub := range crb.Subjects {
			binding.Subjects = append(binding.Subjects, fmt.Sprintf("%s:%s", sub.Kind, sub.Name))
		}
		if crb.RoleRef.Name != spec.cr {
			binding.Misconfigured = true
			binding.Detail = fmt.Sprintf("references ClusterRole %s, expected %s", crb.RoleRef.Name, spec.cr)
		} else if !subjectsIncludeGroup(crb, spec.expectedGroup) {
			binding.Misconfigured = true
			binding.Detail = fmt.Sprintf("expected a subject with group %s", spec.expectedGroup)
		}
		out = append(out, binding)
	}
	return out, nil
}

func subjectsIncludeGroup(crb *rbacv1.ClusterRoleBinding, group string) bool {
	for _, sub := range crb.Subjects {
		if sub.Kind == rbacv1.GroupKind && sub.Name == group {
			return true
		}
	}
	return false
}

// collectKubeletConfig reads the cluster default kubelet configuration that
// kubeadm publishes. Only kubeadm writes it; on every other distribution its
// absence is expected and reported as not applicable, never as an error.
func collectKubeletConfig(ctx context.Context, cs kubernetes.Interface, provider domain.CertProvider, kubeadm bool, now time.Time) (*domain.RotationConfig, domain.CertCheck, *domain.IncidentIssue) {
	check := domain.CertCheck{
		ID:        "kubelet-config",
		Title:     "Kubelet rotation settings (kube-system/kubelet-config)",
		Dimension: "rotation",
		Source:    domain.CertSourceAPI,
	}
	applies := kubeadm || provider.Distribution == domain.KubeDistributionKubeadm
	cm, err := cs.CoreV1().ConfigMaps(kubeSystem).Get(ctx, kubeletConfigName, metav1.GetOptions{})
	if err != nil {
		switch {
		case apierrors.IsNotFound(err) && !applies:
			check.State = domain.CheckNotApplicable
			check.Detail = fmt.Sprintf("Not published on %s; kubelet settings live on each node.", distributionLabel(provider.Distribution))
			return nil, check, nil
		case apierrors.IsNotFound(err):
			check.State = domain.CheckUnknown
			check.Detail = "kubeadm-config exists but kubelet-config was not found (kubeadm before 1.24 names it kubelet-config-1.x). Rotation settings are unknown."
			check.Action = "grep -E 'rotateCertificates|serverTLSBootstrap' /var/lib/kubelet/config.yaml on a node and paste the output"
			return nil, check, nil
		}
		check.State = domain.CheckError
		check.Detail = fmt.Sprintf("could not read kube-system/kubelet-config: %v", err)
		return nil, check, &domain.IncidentIssue{Scope: "kubelet-config", Code: issueCode(err), Message: check.Detail}
	}
	observed := now
	check.ObservedAt = &observed
	data := cm.Data["kubelet"]
	if data == "" {
		for _, v := range cm.Data {
			data = v
			break
		}
	}
	rot := domain.RotationConfig{Source: "kubelet_config_cm"}
	var raw map[string]interface{}
	if err := yaml.Unmarshal([]byte(data), &raw); err != nil {
		check.State = domain.CheckUnknown
		check.Detail = "kubelet-config could not be parsed"
		return &rot, check, nil
	}
	if v, ok := raw["rotateCertificates"].(bool); ok {
		rot.RotateCertificates = &v
	}
	if v, ok := raw["serverTLSBootstrap"].(bool); ok {
		rot.ServerTLSBootstrap = &v
	}
	switch {
	case rot.RotateCertificates == nil:
		check.State = domain.CheckUnknown
		check.Detail = "rotateCertificates is not set in the cluster default; nodes may override it"
	case *rot.RotateCertificates:
		check.State = domain.CheckOK
		check.Detail = "rotateCertificates: true in the cluster default (nodes may override it)"
	default:
		check.State = domain.CheckWarning
		check.Detail = "rotateCertificates: false — kubelet client certificates will not rotate automatically"
	}
	return &rot, check, nil
}

func collectNodes(ctx context.Context, cs kubernetes.Interface) ([]corev1.Node, *domain.IncidentIssue) {
	list, err := cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, &domain.IncidentIssue{
			Scope:   "nodes",
			Code:    issueCode(err),
			Message: fmt.Sprintf("could not list nodes: %v", err),
		}
	}
	return list.Items, nil
}

func nodeRole(node corev1.Node) string {
	for label := range node.Labels {
		if label == "node-role.kubernetes.io/control-plane" || label == "node-role.kubernetes.io/master" {
			return "control-plane"
		}
	}
	return "worker"
}

func distributionLabel(d domain.KubeDistribution) string {
	switch d {
	case domain.KubeDistributionRKE2:
		return "RKE2"
	case domain.KubeDistributionK3s:
		return "k3s"
	case domain.KubeDistributionEKS:
		return "Amazon EKS"
	case domain.KubeDistributionGKE:
		return "Google GKE"
	case domain.KubeDistributionAKS:
		return "Azure AKS"
	case domain.KubeDistributionKubeadm:
		return "kubeadm"
	}
	return "this distribution"
}
