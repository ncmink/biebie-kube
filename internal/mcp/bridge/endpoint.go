package bridge

import "biebie-kube/internal/store"

// Endpoint describes the local IPC bind target.
type Endpoint struct {
	Dir     string
	Address string
}

// DefaultEndpoint resolves the platform-specific bridge address.
func DefaultEndpoint() (Endpoint, error) {
	dir, err := store.McpDataDir()
	if err != nil {
		return Endpoint{}, err
	}
	return endpointFor(dir)
}

func endpointFor(dir string) (Endpoint, error) {
	return platformEndpoint(dir)
}

// AddressFile returns the path helpers read for the live socket or pipe name.
func AddressFile() (string, error) {
	dir, err := store.McpDataDir()
	if err != nil {
		return "", err
	}
	return joinAddressFile(dir), nil
}

func joinAddressFile(dir string) string {
	return dir + "/endpoint.txt"
}

// WriteAddressFile records the live address for helpers (0600).
func WriteAddressFile(address string) error {
	path, err := AddressFile()
	if err != nil {
		return err
	}
	return writeAddressFile(path, address)
}
