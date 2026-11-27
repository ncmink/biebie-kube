//go:build darwin || linux

package bridge

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

const maxUnixPath = 103

func platformListen(e Endpoint) (net.Listener, error) {
	if len(e.Address) > maxUnixPath {
		return nil, fmt.Errorf("socket path is too long")
	}
	if err := os.MkdirAll(e.Dir, 0o700); err != nil {
		return nil, err
	}
	_ = os.Chmod(e.Dir, 0o700)

	if _, err := os.Stat(e.Address); err == nil {
		if aliveUnix(e.Address) {
			return nil, fmt.Errorf("bridge socket busy")
		}
		_ = os.Remove(e.Address)
	}

	ln, err := net.Listen("unix", e.Address)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(e.Address, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

func platformDial(ctx context.Context, address string, timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: timeout}
	return d.DialContext(ctx, "unix", address)
}

func aliveUnix(path string) bool {
	conn, err := net.DialTimeout("unix", path, 250*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func writeAddressFile(path, address string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(address), 0o600)
}