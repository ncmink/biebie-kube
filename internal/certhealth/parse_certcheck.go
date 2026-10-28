package certhealth

import (
	"path"
	"regexp"
	"strings"
	"time"
)

// CertCheckRow is one certificate line from `rke2 certificate check` or
// `k3s certificate check`, or from a CertificateExpirationWarning event.
type CertCheckRow struct {
	File    string
	Subject string
	Usages  []string
	Expires time.Time
	IsCA    bool
}

// CertCheckFile is one certificate file: the leaf it holds and the issuers
// bundled after it. The CLI prints every certificate in a file, so a file name
// repeated on consecutive lines is a chain, not several copies of the leaf.
type CertCheckFile struct {
	File  string
	Leaf  CertCheckRow
	Chain []CertCheckRow
}

// Covers the log states both CLIs print, and the event message the
// supervisor records on the node:
//
//	client-kubelet.crt: certificate system:node:a (ClientAuth) is ok, expires at 2027-06-23T01:04:21Z
//	client-kubelet.crt: certificate system:node:a (ClientAuth) will expire within 30 days at 2027-06-23T01:04:21Z
//	client-kubelet.crt: certificate system:node:a (ClientAuth) expired at 2027-06-23T01:04:21Z
//	agent/client-kubelet.crt: certificate system:node:a will expire within 90 days at 2027-06-23T01:04:21Z
var certCheckLine = regexp.MustCompile(`([A-Za-z0-9_./-]+\.(?:crt|pem)): certificate (\S+(?: \S+)*?)(?: \(([^)]*)\))? (?:is ok, expires|expired|will expire within \d+ days?|expires within \d+ days?) at (\S+)`)

var usagesColumn = regexp.MustCompile(`^[A-Za-z]+(?:,\s*[A-Za-z]+)*$`)

var tableTimeLayouts = []string{
	time.RFC3339,
	"Jan _2, 2006 15:04 MST",
	"Jan _2, 2006 15:04:05 MST",
	"Jan _2 15:04:05 2006 MST",
	"2006-01-02 15:04:05 -0700 MST",
	"2006-01-02 15:04:05 MST",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// ParseRancherCertificateCheck extracts certificate files from RKE2/k3s
// `certificate check` output in log or `--output table` form.
func ParseRancherCertificateCheck(text string) []CertCheckFile {
	var rows []CertCheckRow
	for _, line := range strings.Split(text, "\n") {
		if row, ok := parseCertCheckLogLine(line); ok {
			rows = append(rows, row)
			continue
		}
		if row, ok := parseCertCheckTableLine(line); ok {
			rows = append(rows, row)
		}
	}
	return groupCertCheckRows(rows)
}

func parseCertCheckLogLine(line string) (CertCheckRow, bool) {
	m := certCheckLine.FindStringSubmatch(line)
	if m == nil {
		return CertCheckRow{}, false
	}
	expires, err := time.Parse(time.RFC3339, strings.TrimRight(m[4], ".,;"))
	if err != nil {
		return CertCheckRow{}, false
	}
	row := CertCheckRow{
		File:    path.Base(m[1]),
		Subject: strings.TrimSpace(m[2]),
		Usages:  splitUsages(m[3]),
		Expires: expires.UTC(),
	}
	row.IsCA = rowIsCA(row)
	return row, true
}

// parseCertCheckTableLine reads one `--output table` row. Column order has
// changed between releases, so columns are recognised by content: the file
// name, a usage list, a timestamp, and the subject is the remaining text.
func parseCertCheckTableLine(line string) (CertCheckRow, bool) {
	cols := splitColumns(line)
	if len(cols) < 3 {
		return CertCheckRow{}, false
	}
	var row CertCheckRow
	fileIdx := -1
	for i, c := range cols {
		lower := strings.ToLower(c)
		if strings.HasSuffix(lower, ".crt") || strings.HasSuffix(lower, ".pem") {
			row.File = path.Base(c)
			fileIdx = i
			break
		}
	}
	if fileIdx < 0 {
		return CertCheckRow{}, false
	}
	expiresFound := false
	for i, c := range cols {
		if i == fileIdx {
			continue
		}
		if !expiresFound {
			if t, ok := parseTableTime(c); ok {
				row.Expires = t
				expiresFound = true
				continue
			}
		}
		switch {
		case row.Usages == nil && usagesColumn.MatchString(c) && looksLikeUsages(c):
			row.Usages = splitUsages(c)
		case row.Subject == "" && !isStatusWord(c) && !isResidual(c):
			row.Subject = c
		}
	}
	if !expiresFound || row.Subject == "" {
		return CertCheckRow{}, false
	}
	row.IsCA = rowIsCA(row)
	return row, true
}

// splitColumns splits on runs of two or more spaces or tabs, which is how
// tabwriter pads, so subjects with single spaces stay intact.
var columnGap = regexp.MustCompile(`\t+|\s{2,}`)

func splitColumns(line string) []string {
	var out []string
	for _, c := range columnGap.Split(strings.TrimSpace(line), -1) {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

func parseTableTime(s string) (time.Time, bool) {
	s = strings.Join(strings.Fields(s), " ")
	for _, layout := range tableTimeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

var knownUsages = map[string]bool{
	"clientauth": true, "serverauth": true, "certsign": true, "digitalsignature": true,
	"keyencipherment": true, "crlsign": true, "any": true,
}

func looksLikeUsages(s string) bool {
	for _, u := range splitUsages(s) {
		if !knownUsages[strings.ToLower(u)] {
			return false
		}
	}
	return true
}

func isStatusWord(s string) bool {
	switch strings.ToUpper(s) {
	case "OK", "WARNING", "EXPIRED", "EXPIRING", "NOT YET VALID", "STATUS":
		return true
	}
	return false
}

var residualPattern = regexp.MustCompile(`^-?\d+[ydhms](\d+[dhms])*$|^<invalid>$`)

func isResidual(s string) bool { return residualPattern.MatchString(strings.ToLower(s)) }

func splitUsages(s string) []string {
	var out []string
	for _, u := range strings.Split(s, ",") {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, u)
		}
	}
	return out
}

func rowIsCA(row CertCheckRow) bool {
	for _, u := range row.Usages {
		if strings.EqualFold(u, "CertSign") {
			return true
		}
	}
	if len(row.Usages) > 0 {
		return false
	}
	subj := strings.ToLower(row.Subject)
	return strings.Contains(subj, "-ca@") || strings.HasSuffix(subj, "-ca")
}

// groupCertCheckRows turns consecutive rows for one file into a leaf and its
// chain. A later non-CA row with the leaf's own subject is the same leaf
// printed again (RKE2 servers check agent and server copies) and is merged,
// keeping the earlier expiry.
func groupCertCheckRows(rows []CertCheckRow) []CertCheckFile {
	var files []CertCheckFile
	index := map[string]int{}
	for _, row := range rows {
		i, ok := index[row.File]
		if !ok {
			index[row.File] = len(files)
			files = append(files, CertCheckFile{File: row.File, Leaf: row})
			continue
		}
		f := &files[i]
		switch {
		case f.Leaf.IsCA && !row.IsCA:
			// The first row was the issuer; promote the real leaf.
			f.Chain = append([]CertCheckRow{f.Leaf}, f.Chain...)
			f.Leaf = row
		case !row.IsCA && row.Subject == f.Leaf.Subject:
			if row.Expires.Before(f.Leaf.Expires) {
				f.Leaf.Expires = row.Expires
			}
		case containsSubject(f.Chain, row.Subject):
		default:
			row.IsCA = true
			f.Chain = append(f.Chain, row)
		}
	}
	return files
}

func containsSubject(rows []CertCheckRow, subject string) bool {
	for _, r := range rows {
		if r.Subject == subject {
			return true
		}
	}
	return false
}
