package mcp

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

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

func fakeHelper(t *testing.T, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script helper")
	}
	path := filepath.Join(t.TempDir(), "biebie-kube-mcp")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProbeHelperMatchingDataDir(t *testing.T) {
	path := fakeHelper(t, `echo /data/biebie-kube/mcp`)
	if problem := runProbe(path, "/data/biebie-kube/mcp"); problem != "" {
		t.Fatalf("problem = %q, want none", problem)
	}
}

func TestProbeHelperChannelMismatch(t *testing.T) {
	path := fakeHelper(t, `echo /data/biebie-kube-dev/mcp`)
	if problem := runProbe(path, "/data/biebie-kube/mcp"); problem == "" {
		t.Fatal("a dev helper paired with a release desktop must be reported")
	}
}

func TestProbeHelperWithoutFlagIsOutdated(t *testing.T) {
	path := fakeHelper(t, `exit 2`)
	if problem := runProbe(path, "/data/biebie-kube/mcp"); problem == "" {
		t.Fatal("a helper that rejects --print-data-dir must be reported")
	}
}
