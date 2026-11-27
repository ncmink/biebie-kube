//go:build windows

package bridge

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/Microsoft/go-winio"
)

func platformListen(e Endpoint) (net.Listener, error) {
	if err := os.MkdirAll(e.Dir, 0o700); err != nil {
		return nil, err
	}
	cfg := &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;OW)",
		MessageMode:        true,
		InputBufferSize:    1 << 20,
		OutputBufferSize:   1 << 20,
	}
	return winio.ListenPipe(e.Address, cfg)
}

func platformDial(ctx context.Context, address string, timeout time.Duration) (net.Conn, error) {
	return winio.DialPipeContext(ctx, address)
}

func writeAddressFile(path, address string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(address), 0o600)
}