package grant

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
)

// Cursors bind opaque pagination tokens to a grant and query.
type Cursors struct {
	mu    sync.Mutex
	inner map[string]string // public -> kube continue
	key   []byte
}

// NewCursors creates a cursor store keyed by grant token bytes.
func NewCursors(grantToken []byte) *Cursors {
	sum := sha256.Sum256(grantToken)
	return &Cursors{inner: make(map[string]string), key: sum[:]}
}

func (c *Cursors) Issue(grantID, kind, namespace, kubeContinue string) string {
	if kubeContinue == "" {
		return ""
	}
	public := c.sign(grantID, kind, namespace, kubeContinue)
	c.mu.Lock()
	c.inner[public] = kubeContinue
	c.mu.Unlock()
	return public
}

func (c *Cursors) Resolve(grantID, kind, namespace, public string) (string, error) {
	public = strings.TrimSpace(public)
	if public == "" {
		return "", nil
	}
	c.mu.Lock()
	kube, ok := c.inner[public]
	c.mu.Unlock()
	if !ok {
		return "", fmt.Errorf("stale cursor")
	}
	if c.sign(grantID, kind, namespace, kube) != public {
		return "", fmt.Errorf("cursor mismatch")
	}
	return kube, nil
}

func (c *Cursors) sign(grantID, kind, namespace, kubeContinue string) string {
	mac := hmac.New(sha256.New, c.key)
	_, _ = mac.Write([]byte(grantID + "\x00" + kind + "\x00" + namespace + "\x00" + kubeContinue))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}