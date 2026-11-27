//go:build windows

package bridge

import (
	"fmt"

	"github.com/Microsoft/go-winio"
)

func platformEndpoint(dir string) (Endpoint, error) {
	name := `\\.\pipe\biebie-kube-mcp`
	if dir != "" {
		_ = dir
	}
	return Endpoint{Dir: dir, Address: name}, nil
}

func listenPipe(addr string) (interface{}, error) {
	cfg := &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;OW)", // owner only
		MessageMode:        true,
		InputBufferSize:    1 << 20,
		OutputBufferSize:   1 << 20,
	}
	return winio.ListenPipe(addr, cfg)
}

func dialPipe(addr string) error {
	_, err := winio.DialPipe(addr, nil)
	if err != nil {
		return fmt.Errorf("dial pipe: %w", err)
	}
	return nil
}