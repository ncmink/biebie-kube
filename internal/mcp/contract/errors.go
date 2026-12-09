package contract

// Error codes returned through the MCP bridge.
const (
	ErrGrantDisabled            = "grant_disabled"
	ErrGrantExpired             = "grant_expired"
	ErrGrantRevoked             = "grant_revoked"
	ErrGrantNotFound            = "grant_not_found"
	ErrUnauthorized             = "unauthorized"
	ErrForbiddenScope           = "forbidden_scope"
	ErrStaleEpoch               = "stale_epoch"
	ErrResourceIdentityMismatch = "resource_identity_mismatch"
	ErrDesktopUnavailable       = "desktop_unavailable"
	ErrUnknownTool              = "unknown_tool"
	ErrInvalidInput             = "invalid_input"
	ErrResultTooLarge           = "result_too_large"
	ErrRateLimited              = "rate_limited"
	ErrBusy                     = "busy"
	ErrPartial                  = "partial"
	ErrWithheldByGrant          = "withheld_by_grant"
	// ErrNotFound is returned only after the grant authorized the reference,
	// so it never discloses objects outside the grant.
	ErrNotFound = "not_found"
	// ErrUpstreamForbidden is the desktop's own Kubernetes RBAC refusing a
	// read the grant allows; it is distinct from forbidden_scope.
	ErrUpstreamForbidden = "upstream_forbidden"
	ErrTimeout           = "timeout"
	ErrCanceled          = "canceled"
)
