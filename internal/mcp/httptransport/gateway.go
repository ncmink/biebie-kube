package httptransport

import (
	"context"
	"encoding/json"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
)

// Gateway authenticates remote bearers and dispatches MCP tools.
type Gateway interface {
	AuthorizeHTTPBearer(token string) (publicationID string, expiresUnix int64, secret []byte, err error)
	DispatchRemote(ctx context.Context, secret []byte, tool domain.McpTool, params json.RawMessage) contract.Response
}