package certhealth

import (
	"fmt"
	"strings"
)

// Standard kubelet client certificate paths by distribution.
const (
	KubeletClientCertPathKubeadm = "/var/lib/kubelet/pki/kubelet-client-current.pem"
	KubeletClientCertPathRKE2    = "/var/lib/rancher/rke2/agent/client-kubelet.crt"
	KubeletClientCertPathK3s     = "/var/lib/rancher/k3s/agent/client-kubelet.crt"

	KubeletClientCertNameKubeadm = "kubelet-client-current.pem"
	// RKE2 and k3s share the agent layout and file name.
	KubeletClientCertNameRancher = "client-kubelet.crt"
)

// OpenSSLKubeletClientCommand returns the openssl one-liner for a kubelet client cert path.
func OpenSSLKubeletClientCommand(certPath string) string {
	return fmt.Sprintf("sudo openssl x509 -in %s -noout -dates -subject", certPath)
}

// InferKubeletClientCertName picks a display name when the operator pasted terminal
// output that may include the command line; otherwise defaults to kubeadm layout.
func InferKubeletClientCertName(paste string) string {
	lower := strings.ToLower(paste)
	if strings.Contains(lower, KubeletClientCertNameRancher) || strings.Contains(lower, "/var/lib/rancher/") {
		return KubeletClientCertNameRancher
	}
	return KubeletClientCertNameKubeadm
}

// kubeletClientPKIMarkers are filenames recognised in `ls -l` import paste.
func kubeletClientPKIMarkers() []string {
	return []string{KubeletClientCertNameKubeadm, KubeletClientCertNameRancher}
}
