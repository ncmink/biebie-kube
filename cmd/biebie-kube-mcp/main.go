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
	"biebie-kube/internal/mcp/tools"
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
	if grantID == "" || strings.ContainsAny(grantID, `/\`) || !strings.HasPrefix(grantID, "mcp_") || strings.Contains(grantID, "..") {
		return nil, fmt.Errorf("invalid grant id")
	}
	dir, err := store.McpDataDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, grantID+".token")
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("grant token file is unavailable")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("grant token path is not a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("grant token file is unreadable")
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(decoded) == 0 {
		return nil, fmt.Errorf("grant token file is malformed")
	}
	return decoded, nil
}

func registerTools(server *sdkmcp.Server, token []byte) {
	tools.Register(server, func(ctx context.Context, tool domain.McpTool, params any) (*sdkmcp.CallToolResult, any, error) {
		return callTool(ctx, token, tool, params)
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
