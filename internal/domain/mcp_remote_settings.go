package domain

// McpRemoteTransportState describes the loopback HTTP listener.
type McpRemoteTransportState string

const (
	McpRemoteStopped   McpRemoteTransportState = "stopped"
	McpRemoteDisabled  McpRemoteTransportState = "disabled"
	McpRemoteListening McpRemoteTransportState = "listening"
	McpRemoteFailed    McpRemoteTransportState = "failed"
)

// McpRemoteSettings persist user choices (no secrets).
type McpRemoteSettings struct {
	HttpEnabled        bool     `json:"httpEnabled"`
	ListenHost         string   `json:"listenHost,omitempty"`
	ListenPort         int      `json:"listenPort,omitempty"`
	PublicHTTPSHost    string   `json:"publicHttpsHost,omitempty"`
	AllowedTunnelHosts []string `json:"allowedTunnelHosts,omitempty"`
}

// McpRemoteTransportOverview is Agent Access remote transport status.
type McpRemoteTransportOverview struct {
	State            McpRemoteTransportState `json:"state"`
	LocalEndpoint    string                  `json:"localEndpoint,omitempty"`
	PublicEndpoint   string                  `json:"publicEndpoint,omitempty"`
	ListenHost       string                  `json:"listenHost"`
	ListenPort       int                     `json:"listenPort"`
	Problem          string                  `json:"problem,omitempty"`
	HttpEnabled      bool                    `json:"httpEnabled"`
	PublicHTTPSHost  string                  `json:"publicHttpsHost,omitempty"`
}

// DefaultRemoteBearerLifetimeMin is four hours.
const DefaultRemoteBearerLifetimeMin = 240

// MaxRemoteBearerLifetimeMin is twenty-four hours.
const MaxRemoteBearerLifetimeMin = 1440