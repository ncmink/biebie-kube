package certhealth

import (
	"strings"
	"time"
)

// KubeadmCertRow is one line from kubeadm certs check-expiration.
type KubeadmCertRow struct {
	Name              string
	Residual          string
	Expires           time.Time
	ExternallyManaged bool
	CertificateAuth   string
	IsCA              bool
}

// ParseKubeadmCheckExpiration parses kubeadm certs check-expiration table output.
//
// Lines before or between the tables (prompts, [check-expiration] notices,
// klog warnings like W1026) are ignored because a row is accepted only when its
// EXPIRES columns parse as a timestamp.
func ParseKubeadmCheckExpiration(text string) []KubeadmCertRow {
	var rows []KubeadmCertRow
	inCATable := false

	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		upper := strings.ToUpper(line)
		if strings.HasPrefix(upper, "CERTIFICATE AUTHORITY") {
			inCATable = true
			continue
		}
		if strings.HasPrefix(upper, "CERTIFICATE") || strings.HasPrefix(line, "---") {
			continue
		}

		// Standard kubeadm format:
		//   <name>  <Mon> <DD,> <YYYY> <HH:MM> UTC  <residual>  [<ca>]  <yes|no>
		fields := strings.Fields(line)
		if len(fields) < 7 {
			continue
		}
		if !strings.EqualFold(fields[5], "UTC") {
			continue
		}
		expStr := strings.Join(fields[1:6], " ")
		exp, err := parseKubeadmTime(expStr)
		if err != nil {
			continue
		}

		name := fields[0]
		residual := fields[6]
		last := fields[len(fields)-1]
		ext := strings.EqualFold(last, "yes")

		ca := ""
		isCA := inCATable
		if !inCATable && len(fields) >= 9 {
			ca = fields[7]
		}
		if strings.HasSuffix(strings.ToLower(name), "-ca") || strings.EqualFold(name, "ca") {
			isCA = true
		}

		rows = append(rows, KubeadmCertRow{
			Name:              name,
			Residual:          residual,
			Expires:           exp.UTC(),
			ExternallyManaged: ext,
			CertificateAuth:   ca,
			IsCA:              isCA,
		})
	}
	return rows
}

func parseKubeadmTime(s string) (time.Time, error) {
	layouts := []string{
		"Jan _2, 2006 15:04 UTC",
		"Jan _2, 2006 15:04:05 UTC",
	}
	var lastErr error
	for _, layout := range layouts {
		t, err := time.Parse(layout, s)
		if err == nil {
			return t, nil
		}
		lastErr = err
	}
	return time.Time{}, lastErr
}
