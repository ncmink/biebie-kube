package httptransport

import (
	"fmt"
	"strconv"

	"biebie-kube/internal/domain"
)

// Defaults per approved remote MCP design.
const (
	DefaultHost = "127.0.0.1"
	DefaultPort = 17890
	MountPath   = "/mcp"
)

// Config is the loopback listener and allowed tunnel hostnames.
type Config struct {
	Host               string
	Port               int
	PublicHTTPSHost    string
	ExtraAllowedHosts  []string
}

// ApplyDefaults fills zero fields.
func (c *Config) ApplyDefaults() {
	if c.Host == "" {
		c.Host = DefaultHost
	}
	if c.Port <= 0 {
		c.Port = DefaultPort
	}
}

// FromDomain builds runtime config from persisted settings.
func FromDomain(s domain.McpRemoteSettings) Config {
	return Config{
		Host:              s.ListenHost,
		Port:              s.ListenPort,
		PublicHTTPSHost:   s.PublicHTTPSHost,
		ExtraAllowedHosts: append([]string(nil), s.AllowedTunnelHosts...),
	}
}

// ListenAddress returns host:port for net.Listen.
func (c Config) ListenAddress() string {
	c.ApplyDefaults()
	return fmtListen(c.Host, c.Port)
}

func fmtListen(host string, port int) string {
	return fmt.Sprintf("%s:%s", host, strconv.Itoa(port))
}