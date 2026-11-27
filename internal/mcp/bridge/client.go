package bridge

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
)

// Call issues one tool request to the desktop bridge.
func Call(ctx context.Context, token []byte, tool domain.McpTool, params any) (contract.Response, error) {
	address, err := readAddress()
	if err != nil {
		return contract.Response{}, err
	}
	conn, err := platformDial(ctx, strings.TrimSpace(address), 2*time.Second)
	if err != nil {
		return contract.Response{}, fmt.Errorf("desktop_unavailable: %w", err)
	}
	defer conn.Close()

	var rawParams json.RawMessage
	if params != nil {
		rawParams, err = json.Marshal(params)
		if err != nil {
			return contract.Response{}, err
		}
	}
	wire := struct {
		Token  string          `json:"token"`
		Tool   string          `json:"tool"`
		Params json.RawMessage `json:"params,omitempty"`
	}{
		Token:  base64.StdEncoding.EncodeToString(token),
		Tool:   string(tool),
		Params: rawParams,
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return contract.Response{}, err
	}
	body = append(body, '\n')
	if _, err := conn.Write(body); err != nil {
		return contract.Response{}, err
	}

	reader := bufio.NewReader(io.LimitReader(conn, maxMessageBytes+1))
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return contract.Response{}, err
	}
	var resp contract.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return contract.Response{}, err
	}
	return resp, nil
}

func readAddress() (string, error) {
	path, err := AddressFile()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("desktop_unavailable: %w", err)
	}
	addr := strings.TrimSpace(string(data))
	if addr == "" {
		return "", fmt.Errorf("desktop_unavailable: empty endpoint")
	}
	return addr, nil
}
