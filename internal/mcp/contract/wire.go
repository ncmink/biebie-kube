package contract

import "encoding/json"

// Response is the bridge reply for one tool call. It lives here rather than in
// the desktop dispatcher so the helper can decode it without linking the
// Kubernetes client.
type Response struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Code  string          `json:"code,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}
