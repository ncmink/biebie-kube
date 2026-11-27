//go:build darwin || linux

package bridge

import "path/filepath"

func platformEndpoint(dir string) (Endpoint, error) {
	return Endpoint{Dir: dir, Address: filepath.Join(dir, "bridge.sock")}, nil
}