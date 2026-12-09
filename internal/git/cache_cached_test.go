package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenCachedRefusesMissingMirrorWithoutNetwork(t *testing.T) {
	t.Parallel()
	cache := NewCache(filepath.Join(t.TempDir(), "mirrors"))
	remote, err := ParseRemote("https://example.invalid/org/repo.git")
	if err != nil {
		t.Fatal(err)
	}
	rev, err := ParseRevision("main")
	if err != nil {
		t.Fatal(err)
	}
	_, err = cache.OpenCached(t.Context(), remote, rev)
	if err == nil {
		t.Fatal("expected missing-mirror error")
	}
	if !strings.Contains(err.Error(), "No local mirror") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOpenCachedReadsExistingMirrorWithoutFetch(t *testing.T) {
	origin := repository(t)
	root := filepath.Join(t.TempDir(), "mirrors")
	cache := NewCache(root)

	tree, err := cache.Open(t.Context(), local(origin), revision(t, "main"))
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	commit := tree.Commit()

	// Removing origin makes a subsequent fetch fail; OpenCached must not fetch.
	mirrorDir := filepath.Join(root, directoryFor(local(origin)))
	git(t, mirrorDir, "remote", "remove", "origin")

	again, err := cache.OpenCached(t.Context(), local(origin), revision(t, "main"))
	if err != nil {
		t.Fatalf("OpenCached: %v", err)
	}
	if again.Commit() != commit {
		t.Fatalf("commit = %q, want %q", again.Commit(), commit)
	}
}

// A branch name read from an unfetched mirror names whatever the mirror last
// saw, and a commit made upstream since then is simply absent. Neither may be
// answered by reaching the network.
func TestOpenCachedStaleMirrorResolvesOldBranchAndMissesNewCommit(t *testing.T) {
	origin := repository(t)
	root := filepath.Join(t.TempDir(), "mirrors")
	cache := NewCache(root)

	seeded, err := cache.Open(t.Context(), local(origin), revision(t, "main"))
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	old := seeded.Commit()

	write(t, origin, "apps/payment/prod/deployment.yaml", "kind: Deployment\nmetadata:\n  name: payment-api\nspec:\n  replicas: 3\n")
	git(t, origin, "commit", "-am", "second")
	newer := strings.TrimSpace(gitOutput(t, origin, "rev-parse", "HEAD"))
	if newer == old {
		t.Fatal("origin did not advance")
	}

	stale, err := cache.OpenCached(t.Context(), local(origin), revision(t, "main"))
	if err != nil {
		t.Fatalf("OpenCached main: %v", err)
	}
	if stale.Commit() != old {
		t.Fatalf("cached main = %q, want stale %q (a fetch happened)", stale.Commit(), old)
	}

	_, err = cache.OpenCached(t.Context(), local(origin), revision(t, newer))
	var failure *Error
	if !errors.As(err, &failure) || failure.Kind != ErrorNoRevision {
		t.Fatalf("OpenCached(newer) err = %v, want ErrorNoRevision", err)
	}
	if !strings.Contains(err.Error(), "no branch, tag or commit") {
		t.Fatalf("unexpected message: %v", err)
	}
}

// The mirror is a blob-less partial clone. With origin still reachable, an
// offline read of a blob the mirror never downloaded must fail rather than
// lazily fetch it from the promisor remote.
func TestOpenCachedNeverLazyFetchesMissingBlobs(t *testing.T) {
	origin := repository(t)
	git(t, origin, "config", "uploadpack.allowFilter", "true")
	remote := Remote{url: "file://" + filepath.ToSlash(origin)}
	root := filepath.Join(t.TempDir(), "mirrors")
	cache := NewCache(root)

	online, err := cache.Open(t.Context(), remote, revision(t, "main"))
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	mirror := filepath.Join(root, directoryFor(remote))
	if got := strings.TrimSpace(gitOutput(t, mirror, "config", "--get", "remote.origin.promisor")); got != "true" {
		t.Fatalf("fixture is not a partial clone (promisor=%q)", got)
	}
	if _, err := online.List(t.Context(), directory(t, "apps/payment/prod")); err != nil {
		t.Fatalf("seed list: %v", err)
	}

	offline, err := cache.OpenCached(t.Context(), remote, revision(t, "main"))
	if err != nil {
		t.Fatalf("OpenCached: %v", err)
	}
	// `ls-tree --long` reads blob sizes, so the online listing above already
	// downloaded that directory's blobs; apps/other was never touched.
	if _, err := offline.List(t.Context(), directory(t, "apps/payment/prod")); err != nil {
		t.Fatalf("offline list of a downloaded directory: %v", err)
	}
	if body, err := offline.Read(t.Context(), "apps/other/deployment.yaml"); err == nil {
		t.Fatalf("offline read fetched a blob the mirror did not hold: %q", body)
	}
	if entries, err := offline.List(t.Context(), directory(t, "apps/other")); !errors.Is(err, ErrMirrorIncomplete) {
		t.Fatalf("offline list of undownloaded blobs = %v, %v; want ErrMirrorIncomplete", entries, err)
	}

	// The same read through an online tree does fetch, which is what shows
	// the offline refusal above came from the offline guard and not from an
	// unreadable fixture.
	if _, err := online.Read(t.Context(), "apps/other/deployment.yaml"); err != nil {
		t.Fatalf("online read: %v", err)
	}
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := command.Output()
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return string(out)
}
