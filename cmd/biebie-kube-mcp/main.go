// Biebie Kube MCP helper — stdio MCP front for the desktop bridge.
//
// This binary must not import client-go or reach clusters directly.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/bridge"
	"biebie-kube/internal/store"
)

func main() {
	log.SetOutput(os.Stderr)

	grantID := flag.String("grant", "", "MCP grant id (mcp_…)")
	printDataDir := flag.Bool("print-data-dir", false, "print the grant directory this helper reads, then exit")
	flag.Parse()
	if *printDataDir {
		dir, err := store.McpDataDir()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(dir)
		return
	}
	if *grantID == "" {
		fmt.Fprintln(os.Stderr, "biebie-kube-mcp: --grant is required")
		os.Exit(2)
	}

	token, err := loadToken(*grantID)
	if err != nil {
		log.Fatal(err)
	}

	server := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    "biebie-kube",
		Version: "0.2.24",
	}, nil)

	registerTools(server, token)

	if err := server.Run(context.Background(), &sdkmcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}

func loadToken(grantID string) ([]byte, error) {
	dir, err := store.McpDataDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, grantID+".token")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("grant token file: %w", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, err
	}
	return decoded, nil
}

func registerTools(server *sdkmcp.Server, token []byte) {
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        string(domain.McpToolListSharedClusters),
		Description: "List clusters and namespaces covered by this grant",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, _ struct{}) (*sdkmcp.CallToolResult, any, error) {
		return callTool(ctx, token, domain.McpToolListSharedClusters, nil)
	})

	type listArgs struct {
		ClusterID string `json:"clusterId" jsonschema:"required"`
		Kind      string `json:"kind" jsonschema:"required"`
		Namespace string `json:"namespace" jsonschema:"required"`
		Cursor    string `json:"cursor,omitempty"`
	}
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        string(domain.McpToolListResources),
		Description: "List safe resource summaries for one namespace page",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, args listArgs) (*sdkmcp.CallToolResult, any, error) {
		return callTool(ctx, token, domain.McpToolListResources, args)
	})

	type refArgs struct {
		ClusterID   string `json:"clusterId" jsonschema:"required"`
		Kind        string `json:"kind" jsonschema:"required"`
		Namespace   string `json:"namespace" jsonschema:"required"`
		Name        string `json:"name" jsonschema:"required"`
		ExpectedUID string `json:"expectedUid,omitempty"`
	}
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        string(domain.McpToolGetResourceSummary),
		Description: "Fetch one safe resource summary",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, args refArgs) (*sdkmcp.CallToolResult, any, error) {
		return callTool(ctx, token, domain.McpToolGetResourceSummary, args)
	})

	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        string(domain.McpToolExplainResource),
		Description: "Explain Why for one resource using safe projections",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, args refArgs) (*sdkmcp.CallToolResult, any, error) {
		return callTool(ctx, token, domain.McpToolExplainResource, args)
	})
}

func callTool(ctx context.Context, token []byte, tool domain.McpTool, params any) (*sdkmcp.CallToolResult, any, error) {
	resp, err := bridge.Call(ctx, token, tool, params)
	if err != nil {
		return &sdkmcp.CallToolResult{
			IsError: true,
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: err.Error()}},
		}, nil, nil
	}
	if !resp.OK {
		return &sdkmcp.CallToolResult{
			IsError: true,
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: resp.Error}},
		}, map[string]any{"code": resp.Code, "error": resp.Error}, nil
	}
	var structured any
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &structured); err != nil {
			return nil, nil, err
		}
	}
	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: string(resp.Data)}},
	}, structured, nil
}
