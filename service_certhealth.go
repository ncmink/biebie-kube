package main

import (
	"context"

	"biebie-kube/internal/domain"
)

// CertHealthService exposes read-only certificate health inspection.
type CertHealthService struct{ core *Core }

func (s *CertHealthService) ServiceName() string { return "CertHealthService" }

// GetCertificateHealthReport collects API data and merges session imports.
func (s *CertHealthService) GetCertificateHealthReport(ctx context.Context, clusterID string) (domain.CertHealthReport, error) {
	report, err := s.core.certhealth.Report(ctx, clusterID)
	return report, describe(err)
}

// RefreshCertificateHealthReport is an alias for a fresh collect.
func (s *CertHealthService) RefreshCertificateHealthReport(ctx context.Context, clusterID string) (domain.CertHealthReport, error) {
	return s.GetCertificateHealthReport(ctx, clusterID)
}

// ImportCertificateNodeData parses operator-supplied inspection output.
func (s *CertHealthService) ImportCertificateNodeData(ctx context.Context, clusterID string, req domain.CertImportRequest) (domain.CertImportResult, error) {
	result, err := s.core.certhealth.ImportNodeData(ctx, clusterID, req)
	return result, describe(err)
}

// GetCertificateHealthSettings returns the provider override and optional
// Prometheus reference for one cluster.
func (s *CertHealthService) GetCertificateHealthSettings(_ context.Context, clusterID string) (domain.CertHealthSettings, error) {
	return s.core.certhealth.Settings(clusterID), nil
}

// SetCertificateHealthSettings stores the provider override and optional
// Prometheus reference for one cluster.
func (s *CertHealthService) SetCertificateHealthSettings(_ context.Context, clusterID string, settings domain.CertHealthSettings) error {
	return describe(s.core.certhealth.SetSettings(clusterID, settings))
}

// ClearCertificateNodeImport removes imported data for one node.
func (s *CertHealthService) ClearCertificateNodeImport(_ context.Context, clusterID, nodeName string) error {
	s.core.certhealth.ClearNodeImport(clusterID, nodeName)
	return nil
}
