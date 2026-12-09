package export

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"biebie-kube/internal/argocd"
	"biebie-kube/internal/domain"
)

func TestGitOpsDriftRedaction(t *testing.T) {
	t.Parallel()
	state := domain.SourceState{
		Ref: domain.ResourceRef{Kind: domain.KindDeployment, Namespace: "pay", Name: "api"},
		Search: domain.ManifestSearch{
			Certainty: domain.ManifestExact,
			Commit:    "abcdef0123456789abcdef0123456789abcdef01",
			Reason:    "https://user:ghp_secret@github.com/acme/infra.git",
			Output:    "fatal: auth failed",
			Located:   &domain.ManifestLocation{Repository: "github.com/acme/infra", Path: "apps/api.yaml", Content: "apiVersion: v1\nkind: Secret"},
		},
		Comparison: domain.StateComparison{
			State: domain.ComparisonDiffers, Meaningful: 1,
			Differences: []domain.StateDifference{{
				Path: "spec.template.spec.containers[name=api].env[name=API_KEY].value",
				Kind: domain.DifferenceChanged, Class: domain.DifferenceMeaningful,
				Source: "super-secret", Live: "rotated-secret",
				Explanation: &domain.DifferenceExplanation{
					Summary:   "HPA checkout-hpa scaled replicas",
					ManagedBy: "HorizontalPodAutoscaler / checkout-hpa",
				},
			}},
		},
	}
	out := GitOpsDriftFromSource("c1", state, false)
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, leak := range []string{"ghp_secret", "super-secret", "rotated-secret", "apiVersion", "fatal:", "checkout-hpa"} {
		if strings.Contains(s, leak) {
			t.Fatalf("leaked %q", leak)
		}
	}
	if out.Comparison.Differences[0].Redacted != true {
		t.Fatalf("env diff must be redacted")
	}
}

func TestGitOpsDriftCoverageSeparatesAvailabilityFromCompletion(t *testing.T) {
	t.Parallel()
	ref := domain.ResourceRef{Kind: domain.KindDeployment, Namespace: "pay", Name: "api"}
	sha := "abcdef0123456789abcdef0123456789abcdef01"
	cases := []struct {
		name         string
		state        domain.SourceState
		availability string
		coverage     string
		freshness    string
		reason       string
	}{
		{
			name: "cache miss",
			state: domain.SourceState{Ref: ref,
				Search:     domain.ManifestSearch{Certainty: domain.ManifestTree, Reason: "No local mirror exists for this repository."},
				Comparison: domain.StateComparison{State: domain.ComparisonUnavailable, Blocker: domain.BlockerRepository}},
			availability: "unavailable", coverage: "unavailable", freshness: FreshnessNotObserved, reason: "cache_miss",
		},
		{
			name: "revision not in mirror",
			state: domain.SourceState{Ref: ref,
				Search:     domain.ManifestSearch{Certainty: domain.ManifestTree, Reason: `This repository has no branch, tag or commit called "v9".`},
				Comparison: domain.StateComparison{State: domain.ComparisonUnavailable, Blocker: domain.BlockerRepository}},
			availability: "unavailable", coverage: "unavailable", freshness: FreshnessNotObserved, reason: "revision_not_cached",
		},
		{
			name: "generated manifest",
			state: domain.SourceState{Ref: ref,
				Search:     domain.ManifestSearch{Certainty: domain.ManifestGenerated, Reason: "Rendered by Helm."},
				Comparison: domain.StateComparison{State: domain.ComparisonUnavailable, Blocker: domain.BlockerGenerated}},
			availability: "unavailable", coverage: "unavailable", freshness: FreshnessNotObserved, reason: "generated",
		},
		{
			name: "unsupported or unmanaged source",
			state: domain.SourceState{Ref: ref,
				Search:     domain.ManifestSearch{Certainty: domain.ManifestUnknown},
				Comparison: domain.StateComparison{State: domain.ComparisonUnavailable, Blocker: domain.BlockerUnmanaged}},
			availability: "unavailable", coverage: "unavailable", freshness: FreshnessNotObserved,
		},
		{
			name: "exact pinned equal",
			state: domain.SourceState{Ref: ref,
				Search:     domain.ManifestSearch{Certainty: domain.ManifestExact, Commit: sha, RevisionPinned: true},
				Comparison: domain.StateComparison{State: domain.ComparisonEqual}},
			availability: "available", coverage: "complete", freshness: FreshnessPinnedCommit,
		},
		{
			name: "branch resolved from unfetched mirror",
			state: domain.SourceState{Ref: ref,
				Search:     domain.ManifestSearch{Certainty: domain.ManifestExact, Commit: sha},
				Comparison: domain.StateComparison{State: domain.ComparisonDiffers, Meaningful: 1}},
			availability: "available", coverage: "partial", freshness: FreshnessCachedRefUnverified,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := GitOpsDriftFromSource("c1", tc.state, false)
			if out.RequestState != "completed" || out.ComparisonAvailability != tc.availability ||
				out.Coverage.State != tc.coverage || out.SourceFreshness != tc.freshness ||
				out.Search.ReasonCode != tc.reason {
				t.Fatalf("got availability=%q coverage=%q freshness=%q reason=%q",
					out.ComparisonAvailability, out.Coverage.State, out.SourceFreshness, out.Search.ReasonCode)
			}
		})
	}
}

func TestGitOpsStatusFiltersApplicationNamespaceOnly(t *testing.T) {
	rows := []argocd.ApplicationSummary{
		{App: domain.ArgoApp{Namespace: "team-a", Name: "a1"}, DestinationNamespace: "team-b", InClusterDestination: true},
		{App: domain.ArgoApp{Namespace: "argocd", Name: "guestbook"}, DestinationNamespace: "team-a", InClusterDestination: true},
	}
	out := GitOpsStatusFromApplications("c1", rows, GitOpsStatusOptions{
		AllowAppNS: func(ns string) bool { return ns == "team-a" },
	}, true)
	if len(out.Applications) != 1 || out.Applications[0].Name != "a1" {
		t.Fatalf("got %+v", out.Applications)
	}
}

func TestGitOpsStatusApplicationRowDestinationClusterWithheld(t *testing.T) {
	row := argocd.ApplicationSummary{
		App:                  domain.ArgoApp{Namespace: "argocd", Name: "guestbook", Sync: domain.ArgoOutOfSync},
		DestinationNamespace: "team-b",
		InClusterDestination: false,
	}
	app := safeApplicationRow(row)
	if app.DestinationCluster != "withheld" {
		t.Fatalf("got %q", app.DestinationCluster)
	}
	_ = time.Now()
}
