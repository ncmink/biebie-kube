package certhealth

import (
	"strings"

	"biebie-kube/internal/domain"
)

// ParseKubeletConfigSnippet extracts rotation flags from a config file snippet.
func ParseKubeletConfigSnippet(text string) domain.RotationConfig {
	out := domain.RotationConfig{Source: "imported_file"}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "rotateCertificates:") {
			v := strings.TrimSpace(strings.TrimPrefix(line, "rotateCertificates:"))
			out.RotateCertificates = boolPtr(strings.EqualFold(v, "true"))
		}
		if strings.HasPrefix(line, "serverTLSBootstrap:") {
			v := strings.TrimSpace(strings.TrimPrefix(line, "serverTLSBootstrap:"))
			out.ServerTLSBootstrap = boolPtr(strings.EqualFold(v, "true"))
		}
	}
	return out
}

func boolPtr(b bool) *bool { return &b }
