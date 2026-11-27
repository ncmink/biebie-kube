package mcp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"biebie-kube/internal/store"
)

// HelperStatus is where the stdio helper was found and whether it pairs with
// this desktop.
type HelperStatus struct {
	Path     string
	Searched []string
	Problem  string
}

// Usable reports a helper that exists and reads this desktop's grants.
func (h HelperStatus) Usable() bool { return h.Path != "" && h.Problem == "" }

func helperName() string {
	if runtime.GOOS == "windows" {
		return "biebie-kube-mcp.exe"
	}
	return "biebie-kube-mcp"
}

// helperCandidates lists where the helper may sit relative to the desktop
// executable. The list stays narrow on purpose: the desktop runs whatever it
// finds to probe it, so it must never look in shared directories such as
// /Applications.
func helperCandidates(exe string) []string {
	dir := filepath.Dir(exe)
	out := []string{filepath.Join(dir, helperName())}
	// `wails3 dev` runs a copy of the binary from bin/<app>.dev.app/Contents/MacOS,
	// while the build writes the helper to bin/.
	if filepath.Base(dir) == "MacOS" {
		bundle := filepath.Dir(filepath.Dir(dir))
		if strings.HasSuffix(bundle, ".dev.app") {
			out = append(out, filepath.Join(filepath.Dir(bundle), helperName()))
		}
	}
	return out
}

// LocateHelper finds the helper next to the desktop and checks it reads the
// same grant directory the desktop writes.
func LocateHelper() HelperStatus {
	exe, err := os.Executable()
	if err != nil {
		return HelperStatus{Problem: "cannot resolve the desktop executable path"}
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	status := HelperStatus{Searched: helperCandidates(exe)}
	for _, candidate := range status.Searched {
		if fileExists(candidate) {
			status.Path = candidate
			break
		}
	}
	if status.Path == "" {
		status.Problem = "helper is not installed next to Biebie Kube"
		return status
	}
	want, err := store.McpDataDir()
	if err != nil {
		status.Problem = "cannot resolve the grant directory"
		return status
	}
	status.Problem = probeHelper(status.Path, want)
	return status
}

type probeKey struct {
	path    string
	size    int64
	modTime time.Time
}

var (
	probeMu    sync.Mutex
	probeCache = map[probeKey]string{}
)

// probeHelper asks the helper which grant directory it reads. Results are
// cached per binary so the settings page does not spawn a process per refresh.
func probeHelper(path, want string) string {
	info, err := os.Stat(path)
	if err != nil {
		return "helper cannot be read"
	}
	key := probeKey{path: path, size: info.Size(), modTime: info.ModTime()}
	probeMu.Lock()
	defer probeMu.Unlock()
	if problem, ok := probeCache[key]; ok {
		return problem
	}
	problem := runProbe(path, want)
	probeCache[key] = problem
	return problem
}

func runProbe(path, want string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--print-data-dir").Output()
	if err != nil {
		return "helper is out of date or failed to start; rebuild it with this version"
	}
	got := strings.TrimSpace(string(out))
	if filepath.Clean(got) != filepath.Clean(want) {
		return "helper was built for a different release channel (development vs release) and reads grants from another directory"
	}
	return ""
}
