package mcp

import (
	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/httptransport"
)

func applyRemoteDefaults(s domain.McpRemoteSettings) domain.McpRemoteSettings {
	if s.ListenHost == "" {
		s.ListenHost = httptransport.DefaultHost
	}
	if s.ListenPort <= 0 {
		s.ListenPort = httptransport.DefaultPort
	}
	return s
}