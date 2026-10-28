package certhealth

import (
	"testing"
	"time"

	"biebie-kube/internal/domain"
)

func TestEvaluateExpiry(t *testing.T) {
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	th := domain.DefaultCertThresholds()

	cases := []struct {
		daysOffset int
		want       domain.CertStatus
	}{
		{31, domain.CertStatusHealthy},
		{30, domain.CertStatusWarning},
		{8, domain.CertStatusWarning},
		{7, domain.CertStatusCritical},
		{0, domain.CertStatusCritical},
		{-1, domain.CertStatusExpired},
	}
	for _, c := range cases {
		notAfter := now.AddDate(0, 0, c.daysOffset)
		got, _ := EvaluateExpiry(&notAfter, now, th)
		if got != c.want {
			t.Fatalf("offset %d: got %s want %s", c.daysOffset, got, c.want)
		}
	}

	st, days := EvaluateExpiry(nil, now, th)
	if st != domain.CertStatusUnknown || days != nil {
		t.Fatalf("nil notAfter: got %s %v", st, days)
	}
}

func TestRollupStatus(t *testing.T) {
	if RollupStatus(nil) != domain.CertStatusUnknown {
		t.Fatal("empty rollup")
	}
	recs := []domain.CertRecord{
		{Status: domain.CertStatusHealthy},
		{Status: domain.CertStatusUnknown},
	}
	if RollupStatus(recs) != domain.CertStatusUnknown {
		t.Fatal("unknown should beat healthy")
	}
}
