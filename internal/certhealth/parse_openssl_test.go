package certhealth

import (
	"testing"
)

func TestParseOpenSSLX509(t *testing.T) {
	text := `notBefore=Jan  1 00:00:00 2025 GMT
notAfter=Jan  1 00:00:00 2026 GMT
subject=CN=system:node:worker-1`
	parsed, err := ParseOpenSSLX509(text)
	if err != nil {
		t.Fatal(err)
	}
	if !KubeletClientSubjectMatchesNode(parsed.Subject, "worker-1") {
		t.Fatal("subject should match node")
	}
}

func TestParseOpenSSLX509RKE2SubjectSpacing(t *testing.T) {
	text := `notBefore=Jun 23 01:04:21 2026 GMT
notAfter=Jun 23 01:04:21 2027 GMT
subject=O = system:nodes, CN = system:node:server1`
	parsed, err := ParseOpenSSLX509(text)
	if err != nil {
		t.Fatal(err)
	}
	if NodeNameFromSubject(parsed.Subject) != "server1" {
		t.Fatalf("expected server1, got %q", NodeNameFromSubject(parsed.Subject))
	}
}
