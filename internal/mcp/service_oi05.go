package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/incident"
	"biebie-kube/internal/mcp/authz"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/grant"
)

type certHealthParams struct {
	ClusterID string `json:"clusterId"`
	NodeName  string `json:"nodeName,omitempty"`
}

func (s *Service) getCertificateHealth(ctx context.Context, rec *grant.Record, raw json.RawMessage) Response {
	if err := authz.AuthorizeCertHealthRead(rec); err != nil {
		return fail(contract.ErrForbiddenScope, err.Error())
	}
	var p certHealthParams
	if err := json.Unmarshal(raw, &p); err != nil || p.ClusterID == "" {
		return fail(contract.ErrInvalidInput, "invalid params")
	}
	if p.ClusterID != rec.ClusterID {
		return fail(contract.ErrForbiddenScope, "cluster not granted")
	}
	nodeName := strings.TrimSpace(p.NodeName)
	if nodeName != "" {
		if len(nodeName) > 253 {
			return fail(contract.ErrInvalidInput, "invalid nodeName")
		}
		if err := authz.AuthorizeKind(rec, domain.KindNode); err != nil {
			return fail(contract.ErrForbiddenScope, "node identity not authorized")
		}
	}
	if s.certhealth == nil {
		return fail(contract.ErrDesktopUnavailable, "certificate health is unavailable")
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}

	report, err := s.certhealth.Report(ctx, rec.ClusterID)
	if err != nil {
		return failErr(err)
	}
	if ctx.Err() != nil {
		return failErr(ctx.Err())
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}

	if nodeName != "" {
		if !nodeInCertReport(report, nodeName) {
			return fail(contract.ErrInvalidInput, "node not found")
		}
	}

	exposeNodes := authz.AuthorizeKind(rec, domain.KindNode) == nil
	payload := export.CertHealthFromReport(report, export.CertHealthOptions{
		ExposeNodeIdentity: exposeNodes,
		NodeFilter:         nodeName,
	})
	payload.ClusterID = rec.ClusterID
	payload.SessionEpoch = rec.SessionEpoch
	if truncated, fit := shrinkCertHealthResult(&payload); !fit {
		return fail(contract.ErrResultTooLarge, "result too large")
	} else if truncated {
		payload.Truncated = true
		if payload.Coverage.State == "complete" {
			payload.Coverage.State = "partial"
		}
	}
	if !s.grantStillValid(rec) {
		return failErr(incident.ErrGrantNoLongerValid)
	}
	return success(payload)
}

func nodeInCertReport(report domain.CertHealthReport, name string) bool {
	for _, n := range report.Nodes {
		if n.NodeName == name {
			return true
		}
	}
	for _, rec := range report.Records {
		if rec.Node == name {
			return true
		}
	}
	for _, csr := range report.CSRs {
		if csr.NodeName == name {
			return true
		}
	}
	return false
}

func shrinkCertHealthResult(p *export.CertHealthResult) (truncated bool, fits bool) {
	for attempt := 0; attempt < 64; attempt++ {
		raw, err := json.Marshal(p)
		if err != nil {
			return truncated, false
		}
		if len(raw) <= maxResultBytes {
			return truncated, true
		}
		truncated = true
		switch {
		case len(p.Records) > 1:
			p.Records = p.Records[:len(p.Records)-1]
		case len(p.Findings) > 0:
			p.Findings = p.Findings[:len(p.Findings)-1]
		case len(p.Checks) > 0:
			p.Checks = p.Checks[:len(p.Checks)-1]
		case len(p.CSRs) > 0:
			p.CSRs = p.CSRs[:len(p.CSRs)-1]
		case len(p.Nodes) > 0:
			p.Nodes = p.Nodes[:len(p.Nodes)-1]
		default:
			return truncated, len(raw) <= maxResultBytes
		}
	}
	raw, _ := json.Marshal(p)
	return true, len(raw) <= maxResultBytes
}