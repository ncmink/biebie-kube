package grant

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

const maxCursorsPerGrant = 128

// CursorBinding pins a pagination token to the exact grant, cluster session,
// canonical (apiGroup, resource) identity, namespace scope, and query parameters.
type CursorBinding struct {
	GrantID        string
	ClusterID      string
	SessionEpoch   string
	APIGroup       string
	Resource       string
	NamespaceScope string
	Query          string
}

// CursorState holds server-side continuation state so opaque cursors never
// expose Kubernetes tokens or counts, and 64 KiB payload truncation never skips
// authorized items between pages.
type CursorState struct {
	KubeContinue string
	NextIndex    int
	HasNextIndex bool
	Overflow     []json.RawMessage
}

func (s CursorState) empty() bool {
	return s.KubeContinue == "" && !s.HasNextIndex && len(s.Overflow) == 0
}

type storedCursor struct {
	binding CursorBinding
	state   CursorState
	seq     uint64
}

// Cursors bind opaque pagination tokens to a grant and query.
type Cursors struct {
	mu    sync.Mutex
	inner map[string]storedCursor
	order []string
	seq   uint64
	key   []byte
}

// NewCursors creates a cursor store keyed by grant cursor secret bytes.
func NewCursors(secret []byte) *Cursors {
	sum := sha256.Sum256(secret)
	return &Cursors{
		inner: make(map[string]storedCursor),
		key:   sum[:],
	}
}

// IssuePage stores state and returns an HMAC-signed opaque token bound to binding.
func (c *Cursors) IssuePage(binding CursorBinding, state CursorState) string {
	if state.empty() {
		return ""
	}
	copied := CursorState{
		KubeContinue: state.KubeContinue,
		NextIndex:    state.NextIndex,
		HasNextIndex: state.HasNextIndex,
	}
	if len(state.Overflow) > 0 {
		copied.Overflow = make([]json.RawMessage, len(state.Overflow))
		for i, raw := range state.Overflow {
			copied.Overflow[i] = append(json.RawMessage(nil), raw...)
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	seq := c.seq
	public := c.signPage(binding, copied, seq)

	if len(c.order) >= maxCursorsPerGrant {
		evict := c.order[0]
		c.order = c.order[1:]
		delete(c.inner, evict)
	}
	c.inner[public] = storedCursor{binding: binding, state: copied, seq: seq}
	c.order = append(c.order, public)
	return public
}

// ResolvePage verifies that public belongs to binding and returns its stored state.
func (c *Cursors) ResolvePage(binding CursorBinding, public string) (CursorState, error) {
	public = strings.TrimSpace(public)
	if public == "" {
		return CursorState{}, nil
	}
	c.mu.Lock()
	entry, ok := c.inner[public]
	c.mu.Unlock()
	if !ok {
		return CursorState{}, fmt.Errorf("stale cursor")
	}
	if entry.binding != binding {
		return CursorState{}, fmt.Errorf("cursor scope mismatch")
	}
	expected := c.signPage(entry.binding, entry.state, entry.seq)
	if !hmac.Equal([]byte(expected), []byte(public)) {
		return CursorState{}, fmt.Errorf("cursor mismatch")
	}
	out := CursorState{
		KubeContinue: entry.state.KubeContinue,
		NextIndex:    entry.state.NextIndex,
		HasNextIndex: entry.state.HasNextIndex,
	}
	if len(entry.state.Overflow) > 0 {
		out.Overflow = make([]json.RawMessage, len(entry.state.Overflow))
		for i, raw := range entry.state.Overflow {
			out.Overflow[i] = append(json.RawMessage(nil), raw...)
		}
	}
	return out, nil
}

// Issue preserves compatibility with callers passing (grantID, kind, namespace, kubeContinue).
func (c *Cursors) Issue(grantID, kind, namespace, kubeContinue string) string {
	if kubeContinue == "" {
		return ""
	}
	return c.IssuePage(CursorBinding{
		GrantID:        grantID,
		Resource:       kind,
		NamespaceScope: namespace,
	}, CursorState{KubeContinue: kubeContinue})
}

// Resolve preserves compatibility with callers passing (grantID, kind, namespace, public).
func (c *Cursors) Resolve(grantID, kind, namespace, public string) (string, error) {
	state, err := c.ResolvePage(CursorBinding{
		GrantID:        grantID,
		Resource:       kind,
		NamespaceScope: namespace,
	}, public)
	if err != nil {
		return "", err
	}
	return state.KubeContinue, nil
}

func (c *Cursors) signPage(b CursorBinding, s CursorState, seq uint64) string {
	mac := hmac.New(sha256.New, c.key)
	parts := []string{
		b.GrantID,
		b.ClusterID,
		b.SessionEpoch,
		b.APIGroup,
		b.Resource,
		b.NamespaceScope,
		b.Query,
		s.KubeContinue,
		strconv.Itoa(s.NextIndex),
		strconv.FormatBool(s.HasNextIndex),
		strconv.Itoa(len(s.Overflow)),
		strconv.FormatUint(seq, 10),
	}
	_, _ = mac.Write([]byte(strings.Join(parts, "\x00")))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
