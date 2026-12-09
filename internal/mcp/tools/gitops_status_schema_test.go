package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"biebie-kube/internal/domain"
)

// mode was never part of the get_gitops_status contract: the design selects
// summary or ownership from the presence of kind and name. A stale client that
// sends mode gets a schema validation error, and the handler never runs.
func TestGitOpsStatusRejectsModeAndDocumentsImplicitModes(t *testing.T) {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "t", Version: "0"}, nil)
	routed := 0
	Register(server, func(_ context.Context, _ domain.McpTool, _ any) (*sdkmcp.CallToolResult, any, error) {
		routed++
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "{}"}}}, nil, nil
	})
	st, ct := sdkmcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	session, err := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var tool *sdkmcp.Tool
	for _, candidate := range listed.Tools {
		if candidate.Name == string(domain.McpToolGetGitopsStatus) {
			tool = candidate
		}
	}
	if tool == nil {
		t.Fatal("get_gitops_status not listed")
	}
	schema, _ := json.Marshal(tool.InputSchema)
	if strings.Contains(string(schema), `"mode"`) || !strings.Contains(string(schema), `"additionalProperties":false`) {
		t.Fatalf("schema = %s", schema)
	}
	if !strings.Contains(tool.Description, "no mode parameter") {
		t.Fatalf("description does not document the implicit modes: %q", tool.Description)
	}

	res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      string(domain.McpToolGetGitopsStatus),
		Arguments: map[string]any{"clusterId": "c", "mode": "applications"},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := ""
	for _, c := range res.Content {
		if tc, ok := c.(*sdkmcp.TextContent); ok {
			text += tc.Text
		}
	}
	if !res.IsError || !strings.Contains(text, `"mode"`) || routed != 0 {
		t.Fatalf("mode accepted: isError=%v routed=%d text=%q", res.IsError, routed, text)
	}

	for _, args := range []map[string]any{
		{"clusterId": "c"},
		{"clusterId": "c", "kind": "deployments", "namespace": "ns", "name": "web", "expectedUid": "u"},
	} {
		res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: string(domain.McpToolGetGitopsStatus), Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("documented invocation %v rejected: %v %+v", args, err, res)
		}
	}
	if routed != 2 {
		t.Fatalf("routed = %d, want 2", routed)
	}
}
