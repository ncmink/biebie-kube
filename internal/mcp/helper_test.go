package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const (
	testHelperProbeEnv    = "BIEBIE_TEST_HELPER_PROBE"
	testHelperProbeOutput = "BIEBIE_TEST_HELPER_PROBE_OUT"
)

// TestMain lets the already-verified test binary act as a deterministic
// biebie-kube-mcp subprocess fixture when invoked with --print-data-dir.
// Reusing os.Executable() avoids writing new executables into t.TempDir()
// (which stalls behind macOS syspolicyd/XProtect scans during parallel full-suite
// test runs) and removes the Unix /bin/sh dependency on Windows.
func TestMain(m *testing.M) {
	if mode := os.Getenv(testHelperProbeEnv); mode != "" && len(os.Args) == 2 && os.Args[1] == "--print-data-dir" {
		switch mode {
		case "print":
			fmt.Fprintln(os.Stdout, os.Getenv(testHelperProbeOutput))
			os.Exit(0)
		case "outdated":
			os.Exit(2)
		default:
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

func TestHelperCandidatesPackagedBundleStaysInside(t *testing.T) {
	exe := "/Applications/BiebieKube.app/Contents/MacOS/biebie-kube"
	got := helperCandidates(exe)
	if len(got) != 1 || got[0] != filepath.Join("/Applications/BiebieKube.app/Contents/MacOS", helperName()) {
		t.Fatalf("candidates = %v, want only the bundle's MacOS directory", got)
	}
}

func TestHelperCandidatesDevBundleFindsBin(t *testing.T) {
	exe := "/src/biebie-kube/bin/biebie-kube.dev.app/Contents/MacOS/biebie-kube"
	got := helperCandidates(exe)
	want := filepath.Join("/src/biebie-kube/bin", helperName())
	if len(got) != 2 || got[1] != want {
		t.Fatalf("candidates = %v, want second entry %s", got, want)
	}
}

func TestHelperCandidatesPlainInstallDir(t *testing.T) {
	got := helperCandidates("/usr/local/bin/biebie-kube")
	if len(got) != 1 || got[0] != filepath.Join("/usr/local/bin", helperName()) {
		t.Fatalf("candidates = %v", got)
	}
}

func fakeHelper(t *testing.T, mode, output string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	t.Setenv(testHelperProbeEnv, mode)
	t.Setenv(testHelperProbeOutput, output)
	return exe
}

func TestProbeHelperMatchingDataDir(t *testing.T) {
	path := fakeHelper(t, "print", "/data/biebie-kube/mcp")
	if problem := runProbe(path, "/data/biebie-kube/mcp"); problem != "" {
		t.Fatalf("problem = %q, want none", problem)
	}
}

func TestProbeHelperChannelMismatch(t *testing.T) {
	path := fakeHelper(t, "print", "/data/biebie-kube-dev/mcp")
	if problem := runProbe(path, "/data/biebie-kube/mcp"); problem == "" {
		t.Fatal("a dev helper paired with a release desktop must be reported")
	}
}

func TestProbeHelperWithoutFlagIsOutdated(t *testing.T) {
	path := fakeHelper(t, "outdated", "")
	if problem := runProbe(path, "/data/biebie-kube/mcp"); problem == "" {
		t.Fatal("a helper that rejects --print-data-dir must be reported")
	}
}
