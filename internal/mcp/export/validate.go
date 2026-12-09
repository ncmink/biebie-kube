package export

import (
	"regexp"
	"strings"
	"time"
)

var (
	// kubeObjName accepts standard Kubernetes object names (including colons
	// used on built-in system objects and CSI/EndpointSlice names) up to 253 chars.
	kubeObjName   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._:-]{0,251}[A-Za-z0-9])?$`)
	dnsHostName   = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
	tokenEnum     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:/-]{0,63}$`)
	quantityToken = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+|Ki|Mi|Gi|Ti|Pi|Ei|m|k|M|G|T|P|E)?$`)
	percentToken  = regexp.MustCompile(`^[0-9]{1,3}%$`)
	cronToken     = regexp.MustCompile(`^[@A-Za-z0-9*/,_ -]{1,64}$`)
	labelValToken = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_.-]{0,61}[A-Za-z0-9])?$`)
	versionToken  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+:/-]{0,63}$`)
)

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b == 0x7f {
			return true
		}
	}
	return false
}

// CleanObjectName exports validated object names for other export packages.
func CleanObjectName(raw string) string {
	return cleanObjectName(raw)
}

func cleanObjectName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) > 253 || hasControlChars(s) || !kubeObjName.MatchString(s) {
		return RedactedValue
	}
	return s
}

func cleanRequiredName(raw string) string {
	if out := cleanObjectName(raw); out != "" {
		return out
	}
	return RedactedValue
}

func cleanEnum(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) > 64 || hasControlChars(s) || !tokenEnum.MatchString(s) {
		return RedactedValue
	}
	return s
}

func cleanVersion(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) > 64 || hasControlChars(s) || !versionToken.MatchString(s) {
		return RedactedValue
	}
	return s
}

func cleanQuantity(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) > 32 || hasControlChars(s) || !quantityToken.MatchString(s) {
		return RedactedValue
	}
	return s
}

func cleanImage(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) > 255 || hasControlChars(s) {
		return RedactedValue
	}
	// Strip scheme check and reject any registry userinfo (user:pass@registry/...).
	cleaned := strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	if slash := strings.IndexByte(cleaned, '/'); slash >= 0 {
		if strings.Contains(cleaned[:slash], "@") {
			return RedactedValue
		}
	} else if strings.Contains(cleaned, "@") && !strings.Contains(cleaned, "@sha256:") {
		return RedactedValue
	}
	if !imageValue.MatchString(strings.ToLower(s)) {
		return RedactedValue
	}
	return s
}

func cleanHostname(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if len(s) > 253 || hasControlChars(s) || !dnsHostName.MatchString(s) {
		return RedactedValue
	}
	return s
}

func cleanSchedule(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) > 64 || hasControlChars(s) || !cronToken.MatchString(s) {
		return RedactedValue
	}
	return s
}

func parseRFC3339Ptr(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	u := t.UTC()
	return &u
}

var allowedIdentityLabels = []string{
	"app.kubernetes.io/name",
	"app.kubernetes.io/instance",
	"app.kubernetes.io/component",
	"app.kubernetes.io/part-of",
	"app.kubernetes.io/version",
	"app.kubernetes.io/managed-by",
	"kubernetes.io/metadata.name",
}

var allowedPodSecurityLabels = []string{
	"pod-security.kubernetes.io/enforce",
	"pod-security.kubernetes.io/audit",
	"pod-security.kubernetes.io/warn",
}

func extractSafeLabels(labels map[string]string) map[string]string {
	if len(labels) == 0 {
		return nil
	}
	var out map[string]string
	put := func(k, v string) {
		if out == nil {
			out = make(map[string]string)
		}
		out[k] = v
	}
	for _, key := range allowedIdentityLabels {
		val, ok := labels[key]
		if !ok || val == "" {
			continue
		}
		if len(val) <= 63 && !hasControlChars(val) && labelValToken.MatchString(val) {
			put(key, val)
		} else {
			put(key, RedactedValue)
		}
	}
	for _, key := range allowedPodSecurityLabels {
		val, ok := labels[key]
		if !ok || val == "" {
			continue
		}
		switch val {
		case "privileged", "baseline", "restricted":
			put(key, val)
		default:
			put(key, RedactedValue)
		}
	}
	return out
}
