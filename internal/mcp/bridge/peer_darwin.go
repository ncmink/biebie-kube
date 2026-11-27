//go:build darwin

package bridge

import (
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// peerAuthorized checks the connecting process runs as this user. The 0700
// directory already keeps other users out; this holds if those permissions
// are ever loosened by hand.
func peerAuthorized(conn net.Conn) bool {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	var cred *unix.Xucred
	var credErr error
	err = raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	})
	if err != nil || credErr != nil || cred == nil {
		return false
	}
	return int(cred.Uid) == os.Getuid()
}
