package tools

import (
	"context"
	"sync"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"biebie-kube/internal/domain"
)

func TestRegisterExposesEveryToolAndRoutesByName(t *testing.T) {
	var mu sync.Mutex
	var routed []domain.McpTool
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "t", Version: "0"}, nil)
	Register(server, func(_ context.Context, tool domain.McpTool, _ any) (*sdkmcp.CallToolResult, any, error) {
		mu.Lock()
		routed = append(routed, tool)
		mu.Unlock()
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "{}"}}}, nil, nil
	})

	st, ct := sdkmcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "c", Version: "0"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Tools) != len(Names) {
		t.Fatalf("tools = %d, want %d", len(listed.Tools), len(Names))
	}
	for i, tool := range listed.Tools {
		if tool.Description == "" {
			t.Fatalf("tool %d has no description", i)
		}
	}

	if _, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      string(domain.McpToolGetGrantCapabilities),
		Arguments: map[string]any{},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      string(domain.McpToolExplainResource),
		Arguments: map[string]any{"clusterId": "c", "kind": "pods", "namespace": "ns", "name": "p"},
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(routed) != 2 || routed[0] != domain.McpToolGetGrantCapabilities || routed[1] != domain.McpToolExplainResource {
		t.Fatalf("routed = %v", routed)
	}
}
