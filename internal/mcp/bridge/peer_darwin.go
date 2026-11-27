//go:build darwin

package bridge

import "net"

// peerAuthorized on macOS relies on the 0700/0600 socket path; SO_PEERCRED is unavailable.
func peerAuthorized(conn net.Conn) bool {
	_, ok := conn.(*net.UnixConn)
	return ok
}