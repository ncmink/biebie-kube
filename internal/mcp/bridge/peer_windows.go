//go:build windows

package bridge

import "net"

func peerAuthorized(conn net.Conn) bool {
	_ = conn
	return true
}