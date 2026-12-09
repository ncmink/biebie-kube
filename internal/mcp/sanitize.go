package mcp

import (
	"context"
	"errors"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"biebie-kube/internal/incident"
	"biebie-kube/internal/mcp/authz"
	"biebie-kube/internal/mcp/contract"
)

// sanitizeError maps an upstream failure to a contract code and a fixed
// message. Raw client-go, API server and transport text never leaves the
// desktop: it can carry server URLs, IAM identities or attacker-controlled
// object names.
func sanitizeError(err error) (code, message string) {
	switch {
	case err == nil:
		return contract.ErrPartial, "request failed"
	case errors.Is(err, incident.ErrGrantNoLongerValid):
		return contract.ErrGrantRevoked, "grant ended during the request"
	case errors.Is(err, authz.ErrAmbiguousResource):
		return contract.ErrInvalidInput, authz.ErrAmbiguousResource.Error()
	case errors.Is(err, authz.ErrUnsupportedResource):
		return contract.ErrForbiddenScope, authz.ErrUnsupportedResource.Error()
	case errors.Is(err, authz.ErrAPIIdentityMismatch):
		return contract.ErrForbiddenScope, authz.ErrAPIIdentityMismatch.Error()
	case errors.Is(err, authz.ErrUnsupportedAPIVersion):
		return contract.ErrForbiddenScope, authz.ErrUnsupportedAPIVersion.Error()
	case apierrors.IsNotFound(err):
		return contract.ErrNotFound, "resource not found"
	case apierrors.IsForbidden(err), apierrors.IsUnauthorized(err):
		return contract.ErrUpstreamForbidden, "the desktop's Kubernetes credentials cannot read this resource"
	case apierrors.IsTimeout(err), apierrors.IsServerTimeout(err), errors.Is(err, context.DeadlineExceeded):
		return contract.ErrTimeout, "request timed out"
	case errors.Is(err, context.Canceled):
		return contract.ErrCanceled, "request canceled"
	case apierrors.IsTooManyRequests(err):
		return contract.ErrRateLimited, "the Kubernetes API is throttling requests"
	case apierrors.IsGone(err), apierrors.IsResourceExpired(err):
		return contract.ErrInvalidInput, "pagination cursor expired"
	default:
		return contract.ErrPartial, "resource is unavailable"
	}
}

func failErr(err error) Response {
	code, msg := sanitizeError(err)
	return fail(code, msg)
}
