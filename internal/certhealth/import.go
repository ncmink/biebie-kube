package certhealth

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"biebie-kube/internal/domain"
)

const maxImportBytes = 256 * 1024

// SanitizeImport rejects dangerous paste content.
func SanitizeImport(text string) error {
	if len(text) > maxImportBytes {
		return fmt.Errorf("paste is too large (max %d bytes)", maxImportBytes)
	}
	upper := strings.ToUpper(text)
	if strings.Contains(upper, "PRIVATE KEY-----") {
		return fmt.Errorf("private key material must not be pasted into Biebie Kube")
	}
	return nil
}

// DetectImportKind identifies which command produced the pasted output so the
// operator does not have to choose from a dropdown.
func DetectImportKind(text string) domain.CertImportKind {
	lower := strings.ToLower(text)
	if strings.Contains(lower, "notafter=") {
		return domain.CertImportKubeletClientOpenSSL
	}
	if len(ParseKubeadmCheckExpiration(text)) > 0 {
		return domain.CertImportKubeadmExpiration
	}
	if len(ParseRancherCertificateCheck(text)) > 0 {
		return domain.CertImportRancherCertificateCheck
	}
	if strings.Contains(lower, "rotatecertificates:") || strings.Contains(lower, "servertlsbootstrap:") {
		return domain.CertImportKubeletConfigSnippet
	}
	for _, marker := range kubeletClientPKIMarkers() {
		if strings.Contains(lower, marker) {
			return domain.CertImportKubeletPKILs
		}
	}
	return ""
}

// ImportOutcome is the parse result before it is stored.
type ImportOutcome struct {
	Kind     domain.CertImportKind
	Node     string
	Records  []domain.CertRecord
	Rotation domain.RotationConfig
	// NodeRequired means the paste names no host and none was chosen.
	NodeRequired bool
	Issues       []domain.IncidentIssue
}

func (o *ImportOutcome) fail(code, msg string) ImportOutcome {
	o.Records = nil
	o.Issues = append(o.Issues, domain.IncidentIssue{Scope: "import", Code: code, Message: msg})
	return *o
}

// ParseImport turns validated paste into certificate records attributed to
// one node. knownNodes is the cluster's node list; when it is non-empty every
// node name is resolved against it so one node never appears twice under two
// spellings.
func ParseImport(clusterID string, req domain.CertImportRequest, knownNodes []string, now time.Time, thresholds domain.CertThresholds) ImportOutcome {
	out := ImportOutcome{}
	if err := SanitizeImport(req.Text); err != nil {
		return out.fail("invalid", err.Error())
	}
	out.Kind = req.Kind
	if out.Kind == "" || out.Kind == domain.CertImportAuto {
		out.Kind = DetectImportKind(req.Text)
	}
	selected := strings.TrimSpace(req.NodeName)
	if selected != "" && len(knownNodes) > 0 {
		canonical, ok := ResolveNodeName(selected, knownNodes)
		if !ok {
			return out.fail("unknown_node", fmt.Sprintf("node %q is not in this cluster", selected))
		}
		selected = canonical
	}

	// fromContent is the host the output itself names (a kubelet subject, an
	// RKE2 serving certificate, or the shell prompt). It must agree with an
	// explicit selection, and replaces one only when it matches a real node.
	var fromContent, contentWhy string
	resolve := func() bool {
		if fromContent != "" && len(knownNodes) > 0 {
			if canonical, ok := ResolveNodeName(fromContent, knownNodes); ok {
				fromContent = canonical
			} else if contentWhy == "prompt" {
				fromContent = ""
			} else {
				out.fail("unknown_node", fmt.Sprintf("the pasted output is from node %q, which is not in this cluster", fromContent))
				return false
			}
		}
		switch {
		case selected != "" && fromContent != "" && !strings.EqualFold(selected, fromContent) && contentWhy != "prompt":
			out.fail("subject_mismatch", fmt.Sprintf("the pasted output is from node %q (%s), not the selected node %q", fromContent, contentWhy, selected))
			return false
		case selected != "":
			out.Node = selected
		case fromContent != "":
			out.Node = fromContent
		default:
			out.NodeRequired = true
			out.fail("node_required", "this output does not name the host it came from; choose the node it was run on")
			return false
		}
		return true
	}
	promptHost := PromptHost(req.Text)

	switch out.Kind {
	case domain.CertImportKubeadmExpiration:
		rows := ParseKubeadmCheckExpiration(req.Text)
		if len(rows) == 0 {
			return out.fail("parse", "no valid certificate rows found in kubeadm check-expiration output")
		}
		fromContent, contentWhy = promptHost, "prompt"
		if !resolve() {
			return out
		}
		for _, row := range rows {
			typ := domain.CertTypeKubeadmControlPlane
			if row.IsCA {
				typ = domain.CertTypeKubeadmCA
			}
			exp := row.Expires
			ext := row.ExternallyManaged
			rec := importedRecord(clusterID, out.Node, typ, row.Name, now, "kubeadm certs check-expiration")
			rec.Issuer = row.CertificateAuth
			rec.NotAfter = &exp
			rec.ExternallyManaged = &ext
			ApplyStatus(&rec, now, thresholds)
			out.Records = append(out.Records, rec)
		}

	case domain.CertImportRancherCertificateCheck:
		files := ParseRancherCertificateCheck(req.Text)
		if len(files) == 0 {
			return out.fail("parse", "no certificate lines found in certificate check output")
		}
		fromContent, contentWhy = rancherNode(files)
		if fromContent == "" {
			fromContent, contentWhy = promptHost, "prompt"
		}
		if !resolve() {
			return out
		}
		tool := "certificate check"
		if strings.Contains(strings.ToLower(req.Text), "k3s") {
			tool = "k3s certificate check"
		} else if strings.Contains(strings.ToLower(req.Text), "rke2") {
			tool = "rke2 certificate check"
		}
		for _, f := range files {
			rec := fileRecord(f, clusterID, out.Node, now, thresholds)
			rec.Provenance = "pasted " + tool
			out.Records = append(out.Records, rec)
		}
		out.Records = append(out.Records, chainCARecords(files, clusterID, out.Node, now, thresholds, "pasted "+tool)...)

	case domain.CertImportKubeletClientOpenSSL:
		blocks, err := ParseOpenSSLX509Blocks(req.Text)
		if err != nil {
			return out.fail("parse", err.Error())
		}
		leaf := blocks[0]
		isKubelet := NodeNameFromSubject(leaf.Subject) != ""
		if isKubelet {
			fromContent, contentWhy = NodeNameFromSubject(leaf.Subject), "certificate subject"
		} else {
			fromContent, contentWhy = promptHost, "prompt"
		}
		if !resolve() {
			return out
		}
		typ := domain.CertTypeKubeletClient
		name := InferKubeletClientCertName(req.Text)
		if !isKubelet {
			typ = domain.CertTypeOpenSSLLeaf
			name = OpenSSLInputName(req.Text)
		}
		rec := importedRecord(clusterID, out.Node, typ, name, now, "pasted openssl x509")
		rec.Subject = leaf.Subject
		rec.Issuer = leaf.Issuer
		rec.NotBefore = timePtr(leaf.NotBefore)
		rec.NotAfter = timePtr(leaf.NotAfter)
		for _, b := range blocks[1:] {
			na := b.NotAfter
			st, days := EvaluateExpiry(&na, now, thresholds)
			rec.Chain = append(rec.Chain, domain.CertChainEntry{Subject: b.Subject, NotAfter: &na, DaysRemaining: days, Status: st})
		}
		ApplyStatus(&rec, now, thresholds)
		out.Records = append(out.Records, rec)

	case domain.CertImportKubeletConfigSnippet:
		fromContent, contentWhy = promptHost, "prompt"
		if !resolve() {
			return out
		}
		out.Rotation = ParseKubeletConfigSnippet(req.Text)

	case domain.CertImportKubeletPKILs:
		fromContent, contentWhy = promptHost, "prompt"
		if !resolve() {
			return out
		}
		rec := importedRecord(clusterID, out.Node, domain.CertTypeKubeletClient, InferKubeletClientCertName(req.Text), now, "pasted ls -l")
		rec.Status = domain.CertStatusUnknown
		rec.Reason = "symlink metadata only; paste openssl output for expiry"
		rec.FileHealth = parseLsOutput(req.Text)
		out.Records = append(out.Records, rec)

	default:
		return out.fail("unrecognised", "could not recognise pasted output; paste output from `openssl x509 -noout -dates -subject`, `kubeadm certs check-expiration`, `rke2 certificate check` or `k3s certificate check`")
	}
	return out
}

func importedRecord(clusterID, node string, typ domain.CertType, name string, now time.Time, provenance string) domain.CertRecord {
	return domain.CertRecord{
		ClusterID:   clusterID,
		Node:        node,
		Type:        typ,
		Name:        name,
		Source:      domain.CertSourceImported,
		Provenance:  provenance,
		CollectedAt: now,
		Freshness:   domain.FreshnessFresh,
	}
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// rancherNode reads the node from the kubelet client subject, falling back to
// the kubelet serving certificate, whose subject is the node's hostname.
func rancherNode(files []CertCheckFile) (string, string) {
	for _, f := range files {
		if f.File == KubeletClientCertNameRancher {
			if n := NodeNameFromSubject(f.Leaf.Subject); n != "" {
				return n, "client-kubelet.crt subject"
			}
		}
	}
	for _, f := range files {
		if f.File == "serving-kubelet.crt" && !f.Leaf.IsCA && f.Leaf.Subject != "" {
			return f.Leaf.Subject, "serving-kubelet.crt subject"
		}
	}
	return "", ""
}

// fileRecord maps one certificate file to a record for its leaf, carrying
// the chain bundled with it.
func fileRecord(f CertCheckFile, clusterID, node string, now time.Time, thresholds domain.CertThresholds) domain.CertRecord {
	exp := f.Leaf.Expires
	rec := domain.CertRecord{
		ClusterID:   clusterID,
		Node:        node,
		Name:        f.File,
		Subject:     f.Leaf.Subject,
		NotAfter:    &exp,
		Source:      domain.CertSourceImported,
		CollectedAt: now,
		Freshness:   domain.FreshnessFresh,
	}
	switch {
	case f.Leaf.IsCA:
		rec.Type = domain.CertTypeRancherCA
	case f.File == KubeletClientCertNameRancher:
		rec.Type = domain.CertTypeKubeletClient
	case f.File == "serving-kubelet.crt":
		rec.Type = domain.CertTypeKubeletServing
	default:
		rec.Type = domain.CertTypeRancherComponent
	}
	for _, c := range f.Chain {
		na := c.Expires
		st, days := EvaluateExpiry(&na, now, thresholds)
		rec.Chain = append(rec.Chain, domain.CertChainEntry{Subject: c.Subject, NotAfter: &na, DaysRemaining: days, Status: st})
		if rec.Issuer == "" {
			rec.Issuer = c.Subject
		}
	}
	ApplyStatus(&rec, now, thresholds)
	return rec
}

// chainCARecords lists each CA from the chains once, so CA expiry is tracked
// without repeating it under every leaf it signed.
func chainCARecords(files []CertCheckFile, clusterID, node string, now time.Time, thresholds domain.CertThresholds, provenance string) []domain.CertRecord {
	seen := map[string]bool{}
	for _, f := range files {
		if f.Leaf.IsCA {
			seen[f.Leaf.Subject] = true
		}
	}
	var out []domain.CertRecord
	for _, f := range files {
		for _, c := range f.Chain {
			if seen[c.Subject] {
				continue
			}
			seen[c.Subject] = true
			exp := c.Expires
			name, _, _ := strings.Cut(c.Subject, "@")
			rec := importedRecord(clusterID, node, domain.CertTypeRancherCA, name, now, provenance)
			rec.Subject = c.Subject
			rec.NotAfter = &exp
			ApplyStatus(&rec, now, thresholds)
			out = append(out, rec)
		}
	}
	return out
}

// markStale keeps the dates for reference but stops a record from counting:
// stale evidence is reported unknown, never healthy.
func markStale(rec *domain.CertRecord, why string) {
	rec.Freshness = domain.FreshnessStale
	if rec.Status != domain.CertStatusExpired {
		rec.Status = domain.CertStatusUnknown
	}
	rec.Reason = strings.TrimSpace(why + "; re-run the check on the node to refresh it")
}

// ResolveNodeName matches a name from pasted output to a cluster node: exact,
// then case-insensitive, then a unique short-name match in either direction.
func ResolveNodeName(name string, nodes []string) (string, bool) {
	name = strings.TrimSpace(name)
	for _, n := range nodes {
		if n == name {
			return n, true
		}
	}
	for _, n := range nodes {
		if strings.EqualFold(n, name) {
			return n, true
		}
	}
	short := func(s string) string { h, _, _ := strings.Cut(strings.ToLower(s), "."); return h }
	match := ""
	for _, n := range nodes {
		if short(n) == short(name) {
			if match != "" {
				return "", false
			}
			match = n
		}
	}
	return match, match != ""
}

var promptPattern = regexp.MustCompile(`(?m)^\s*(?:\[)?[A-Za-z0-9_.-]+@([A-Za-z0-9_.-]+)[:\s~\]]`)

// PromptHost reads the host from a pasted shell prompt such as
// "root@server1:~#". It is only a hint: callers accept it when it names a
// node in the cluster.
func PromptHost(text string) string {
	m := promptPattern.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return m[1]
}

var opensslInput = regexp.MustCompile(`-in\s+(\S+)`)

// OpenSSLInputName names a pasted openssl result after the file it read.
func OpenSSLInputName(text string) string {
	if m := opensslInput.FindStringSubmatch(text); m != nil {
		return path.Base(m[1])
	}
	return "openssl x509"
}

func parseLsOutput(text string) *domain.CertFileHealth {
	fh := &domain.CertFileHealth{PathPresent: false}
	for _, line := range strings.Split(text, "\n") {
		matched := false
		for _, marker := range kubeletClientPKIMarkers() {
			if strings.Contains(line, marker) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		fh.PathPresent = true
		parts := strings.Fields(line)
		if len(parts) >= 2 && strings.HasPrefix(parts[0], "l") {
			fh.SymlinkTarget = parts[len(parts)-1]
			fh.SymlinkResolves = fh.SymlinkTarget != ""
		} else if len(parts) > 0 {
			fh.SymlinkResolves = true
		}
	}
	return fh
}
