package contract

// Error codes returned through the MCP bridge.
const (
	ErrGrantDisabled      = "grant_disabled"
	ErrGrantExpired       = "grant_expired"
	ErrGrantRevoked       = "grant_revoked"
	ErrGrantNotFound      = "grant_not_found"
	ErrUnauthorized       = "unauthorized"
	ErrForbiddenScope     = "forbidden_scope"
	ErrStaleEpoch         = "stale_epoch"
	ErrDesktopUnavailable = "desktop_unavailable"
	ErrUnknownTool        = "unknown_tool"
	ErrInvalidInput       = "invalid_input"
	ErrResultTooLarge     = "result_too_large"
	ErrRateLimited        = "rate_limited"
	ErrBusy               = "busy"
	ErrPartial            = "partial"
	ErrWithheldByGrant    = "withheld_by_grant"
)
