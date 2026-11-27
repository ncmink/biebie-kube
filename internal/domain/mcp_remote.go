package domain

import "time"

// McpRemoteBearerPrefix marks a remote HTTP credential. Local grant tokens never use it.
const McpRemoteBearerPrefix = "rmcp_"

// McpRemotePublication is an active remote HTTP bearer bound to one grant (no secret).
type McpRemotePublication struct {
	ID              string    `json:"id"`
	GrantID         string    `json:"grantId"`
	ClientLabel     string    `json:"clientLabel,omitempty"`
	ClusterID       string    `json:"clusterId,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
	ExpiresAt       time.Time `json:"expiresAt"`
	RemainingTTLSec int64      `json:"remainingTtlSec,omitempty"`
	RotatedAt       *time.Time `json:"rotatedAt,omitempty"`
	LastAccessAt    *time.Time `json:"lastAccessAt,omitempty"`
}

// McpRemotePublicationInput controls remote bearer minting.
type McpRemotePublicationInput struct {
	GrantID     string `json:"grantId"`
	LifetimeMin int    `json:"lifetimeMin,omitempty"`
}

// McpRemotePublicationCreated is returned once when a bearer is minted or rotated.
type McpRemotePublicationCreated struct {
	Publication McpRemotePublication `json:"publication"`
	// Bearer is shown once; never persisted in the UI model or logs.
	Bearer string `json:"bearer"`
}