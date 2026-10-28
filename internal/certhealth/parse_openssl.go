package certhealth

import (
	"fmt"
	"strings"
	"time"
)

// OpenSSLX509Dates holds parsed openssl -dates -subject [-issuer] output.
type OpenSSLX509Dates struct {
	NotBefore time.Time
	NotAfter  time.Time
	Subject   string
	Issuer    string
}

// ParseOpenSSLX509 parses openssl x509 -noout -dates -subject output and
// returns the first certificate.
func ParseOpenSSLX509(text string) (OpenSSLX509Dates, error) {
	blocks, err := ParseOpenSSLX509Blocks(text)
	if err != nil {
		return OpenSSLX509Dates{}, err
	}
	return blocks[0], nil
}

// ParseOpenSSLX509Blocks splits output covering several certificates (for
// example one run per certificate in a bundle) into one entry each; the first
// is the leaf and the rest its chain. A field repeating starts a new entry.
func ParseOpenSSLX509Blocks(text string) ([]OpenSSLX509Dates, error) {
	var out []OpenSSLX509Dates
	var cur OpenSSLX509Dates
	seen := map[string]bool{}
	flush := func() {
		if !cur.NotAfter.IsZero() {
			out = append(out, cur)
		}
		cur = OpenSSLX509Dates{}
		seen = map[string]bool{}
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		switch key {
		case "notBefore", "notAfter", "subject", "issuer":
		default:
			continue
		}
		if seen[key] {
			flush()
		}
		seen[key] = true
		switch key {
		case "notBefore", "notAfter":
			t, err := parseOpenSSLTime(val)
			if err != nil {
				return nil, err
			}
			if key == "notBefore" {
				cur.NotBefore = t
			} else {
				cur.NotAfter = t
			}
		case "subject":
			cur.Subject = strings.TrimSpace(val)
		case "issuer":
			cur.Issuer = strings.TrimSpace(val)
		}
	}
	flush()
	if len(out) == 0 {
		return nil, fmt.Errorf("could not find notAfter in openssl output")
	}
	return out, nil
}

func parseOpenSSLTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	s = strings.Join(strings.Fields(s), " ")
	// OpenSSL default: "Jan 2 15:04:05 2026 GMT"
	layouts := []string{
		"Jan _2 15:04:05 2006 GMT",
		time.RFC3339,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognised date %q", s)
}

// KubeletClientSubjectMatchesNode checks CN=system:node:<name>.
func KubeletClientSubjectMatchesNode(subject, nodeName string) bool {
	nodeName = strings.TrimSpace(nodeName)
	if nodeName == "" {
		return false
	}
	if extracted := NodeNameFromSubject(subject); extracted != "" {
		return strings.EqualFold(extracted, nodeName)
	}
	folded := strings.ToLower(subject)
	want := "system:node:" + strings.ToLower(nodeName)
	return strings.Contains(folded, want) || strings.Contains(folded, "cn="+want)
}

// NodeNameFromSubject extracts <nodeName> from a kubelet client subject like
// "O=system:nodes, CN=system:node:worker-1" or "subject=O = system:nodes, CN = system:node:worker-1".
func NodeNameFromSubject(subject string) string {
	idx := strings.Index(strings.ToLower(subject), "system:node:")
	if idx < 0 {
		return ""
	}
	rest := subject[idx+len("system:node:"):]
	for i, r := range rest {
		if r == ',' || r == '/' || r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return strings.TrimSpace(rest[:i])
		}
	}
	return strings.TrimSpace(rest)
}
