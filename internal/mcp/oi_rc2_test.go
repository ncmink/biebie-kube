package mcp

import (
	"encoding/json"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
)

func rc2IdentityGrant(h *harness) []byte {
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{
			domain.PermDeploy, domain.PermGitOpsArgoCD, domain.PermGitOpsDrift,
		},
		tools: []domain.McpTool{
			domain.McpToolGetResourceSummary, domain.McpToolExplainResource,
			domain.McpToolGetRelatedResources, domain.McpToolGetGitopsStatus,
			domain.McpToolGetGitopsDrift,
		},
	})
	return token
}

func webRef(h *harness, uid string) map[string]string {
	p := map[string]string{
		"clusterId": h.clusterID, "kind": "deployments", "namespace": "team-a", "name": "web",
	}
	if uid != "" {
		p["expectedUid"] = uid
	}
	return p
}

// replaceAfterFirstGet makes every GET of deployments/web after the first one
// return an object with a different UID, as if it were deleted and recreated
// with the same name while the request was running.
func replaceAfterFirstGet(h *harness) {
	var gets atomic.Int32
	h.dyn.PrependReactor("get", "deployments", func(action k8stesting.Action) (bool, runtime.Object, error) {
		get, ok := action.(k8stesting.GetAction)
		if !ok || get.GetName() != "web" || gets.Add(1) == 1 {
			return false, nil, nil
		}
		obj := &unstructured.Unstructured{}
		obj.SetAPIVersion("apps/v1")
		obj.SetKind("Deployment")
		obj.SetNamespace("team-a")
		obj.SetName("web")
		obj.SetUID("uid-recreated")
		return true, obj, nil
	})
}

func TestRC2ExpectedUIDAcrossResourceTools(t *testing.T) {
	tools := []domain.McpTool{
		domain.McpToolGetResourceSummary, domain.McpToolExplainResource,
		domain.McpToolGetRelatedResources, domain.McpToolGetGitopsStatus,
		domain.McpToolGetGitopsDrift,
	}
	for _, tool := range tools {
		t.Run(string(tool), func(t *testing.T) {
			h := newHarness(t, harnessOptions{})
			token := rc2IdentityGrant(h)

			if resp := h.call(token, tool, webRef(h, "uid-deploy")); !resp.OK {
				t.Fatalf("matching uid: %+v", resp)
			}
			if resp := h.call(token, tool, webRef(h, "")); !resp.OK {
				t.Fatalf("omitted uid: %+v", resp)
			}
			resp := h.call(token, tool, webRef(h, "uid-from-a-deleted-object"))
			if resp.OK || resp.Code != contract.ErrResourceIdentityMismatch {
				t.Fatalf("mismatched uid: %+v", resp)
			}
			if resp.Code == contract.ErrStaleEpoch {
				t.Fatal("identity mismatch must not be reported as stale_epoch")
			}
		})
	}
}

func TestRC2DriftMismatchStopsBeforeOwnershipLookup(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	token := rc2IdentityGrant(h)
	h.log.reset()
	resp := h.call(token, domain.McpToolGetGitopsDrift, webRef(h, "uid-stale"))
	if resp.OK || resp.Code != contract.ErrResourceIdentityMismatch {
		t.Fatalf("resp %+v", resp)
	}
	for _, action := range h.log.snapshot() {
		if strings.Contains(action, "applications") || strings.HasPrefix(action, "list ") {
			t.Fatalf("ownership or list collection ran after identity mismatch: %v", h.log.snapshot())
		}
	}
}

func TestRC2RecreatedResourceIsRejected(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	token := rc2IdentityGrant(h)
	if err := h.dyn.Tracker().Delete(
		appsDeploymentsGVR, "team-a", "web"); err != nil {
		t.Fatal(err)
	}
	obj := &unstructured.Unstructured{}
	obj.SetAPIVersion("apps/v1")
	obj.SetKind("Deployment")
	obj.SetNamespace("team-a")
	obj.SetName("web")
	obj.SetUID("uid-recreated")
	if err := h.dyn.Tracker().Add(obj); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []domain.McpTool{domain.McpToolGetGitopsDrift, domain.McpToolExplainResource} {
		resp := h.call(token, tool, webRef(h, "uid-deploy"))
		if resp.OK || resp.Code != contract.ErrResourceIdentityMismatch {
			t.Fatalf("%s with pre-recreation uid: %+v", tool, resp)
		}
	}
}

func TestRC2MidRequestReplacementDiscardsResult(t *testing.T) {
	for _, tool := range []domain.McpTool{
		domain.McpToolGetGitopsDrift, domain.McpToolExplainResource,
		domain.McpToolGetGitopsStatus, domain.McpToolGetRelatedResources,
	} {
		t.Run(string(tool), func(t *testing.T) {
			h := newHarness(t, harnessOptions{})
			token := rc2IdentityGrant(h)
			replaceAfterFirstGet(h)
			resp := h.call(token, tool, webRef(h, "uid-deploy"))
			if resp.OK || resp.Code != contract.ErrResourceIdentityMismatch {
				t.Fatalf("replacement during request: %+v", resp)
			}
		})
	}
}

func TestRC2DriftCacheMissIsNotCompleteCoverage(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	token := rc2IdentityGrant(h)
	resp := h.call(token, domain.McpToolGetGitopsDrift, webRef(h, "uid-deploy"))
	if !resp.OK {
		t.Fatalf("resp %+v", resp)
	}
	var out export.GitOpsDriftResult
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatal(err)
	}
	if out.RequestState != "completed" || out.ComparisonAvailability != "unavailable" ||
		out.Coverage.State != "unavailable" || out.Comparison.State != "unavailable" {
		t.Fatalf("drift without a comparison claimed coverage: %+v", out)
	}
}

func TestRC2BuildProvenanceIsSanitized(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	h.svc.SetBuildMetadata(BuildMetadata{Version: "0.2.24"})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods},
		tools: []domain.McpTool{domain.McpToolListResources},
	})
	resp := h.call(token, domain.McpToolGetGrantCapabilities, nil)
	if !resp.OK {
		t.Fatalf("resp %+v", resp)
	}
	var caps GrantCapabilities
	if err := json.Unmarshal(resp.Data, &caps); err != nil {
		t.Fatal(err)
	}
	b := caps.Build
	if b.Version != "0.2.24" || b.Channel != "development" || b.RegisteredToolCount != 13 {
		t.Fatalf("build = %+v", b)
	}
	if b.Revision != "unknown" && !vcsRevision.MatchString(b.Revision) {
		t.Fatalf("revision = %q", b.Revision)
	}
	if b.Modified != "unknown" && b.Modified != "true" && b.Modified != "false" {
		t.Fatalf("modified = %q", b.Modified)
	}
	body := string(resp.Data)
	for _, leak := range []string{"/Users/", "/home/", `C:\\`, "GOPATH", "HOME="} {
		if strings.Contains(body, leak) {
			t.Fatalf("capabilities leaked %q", leak)
		}
	}

	if got := currentBuildCapabilities(BuildMetadata{Version: "1.0.0 /Users/someone/build"}).Version; got != "unknown" {
		t.Fatalf("unvalidated version exported: %q", got)
	}
}

func TestRC3BuildRevisionSourcePrecedence(t *testing.T) {
	const sha = "93b6063082cbf5e7a7a73eacfc3d75d797182b88"
	const other = "1111111111111111111111111111111111111111"
	vcs := func(rev, modified string) *debug.BuildInfo {
		return &debug.BuildInfo{GoVersion: "go1.26.6", Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: rev}, {Key: "vcs.modified", Value: modified},
			{Key: "vcs.time", Value: "2026-11-27T15:44:45Z"},
		}}
	}
	noVCS := &debug.BuildInfo{GoVersion: "go1.26.6", Settings: []debug.BuildSetting{{Key: "-buildvcs", Value: "false"}}}
	for _, tc := range []struct {
		name               string
		meta               BuildMetadata
		info               *debug.BuildInfo
		rev, mod, src, rtm string
	}{
		{"go stamp wins", BuildMetadata{Revision: other, Modified: "false"}, vcs(sha, "true"), sha, "true", "go_buildinfo", "2026-11-27T15:44:45Z"},
		{"-buildvcs=false falls back to task stamp", BuildMetadata{Revision: sha, Modified: "false"}, noVCS, sha, "false", "build_metadata", ""},
		{"no stamp anywhere", BuildMetadata{}, noVCS, "unknown", "unknown", "unavailable", ""},
		{"modified without revision is not reported", BuildMetadata{Modified: "true"}, noVCS, "unknown", "unknown", "unavailable", ""},
		{"malformed revision rejected", BuildMetadata{Revision: "HEAD /Users/x", Modified: "true"}, noVCS, "unknown", "unknown", "unavailable", ""},
		{"malformed modified is unknown", BuildMetadata{Revision: sha, Modified: "yes"}, noVCS, sha, "unknown", "build_metadata", ""},
		{"no build info at all", BuildMetadata{Revision: sha, Modified: "true"}, nil, sha, "true", "build_metadata", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := buildCapabilities(tc.meta, tc.info)
			if got.Revision != tc.rev || got.Modified != tc.mod || got.RevisionSource != tc.src || got.RevisionTime != tc.rtm {
				t.Fatalf("got %+v", got)
			}
			if got.RegisteredToolCount != 13 || got.Channel != "development" {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func rows(n int) []domain.ResourceRow {
	return make([]domain.ResourceRow, n)
}

func TestRC2SummaryRollupCountSemantics(t *testing.T) {
	cases := []struct {
		name       string
		pages      []summaryPage
		collection string
		semantics  string
		exactTotal *int
		lowerBound int
	}{
		{"exactly 100, no continue", []summaryPage{{rows: rows(100)}}, "complete", "exact", ptr(100), 100},
		{"100 with more pages", []summaryPage{{rows: rows(100), more: true}}, "truncated", "lower_bound", nil, 100},
		{"multiple namespaces, one truncated", []summaryPage{{rows: rows(40)}, {rows: rows(100), more: true}}, "truncated", "lower_bound", nil, 140},
		{"multiple namespaces, all complete", []summaryPage{{rows: rows(40)}, {rows: rows(99)}}, "complete", "exact", ptr(139), 139},
		{"one list failed", []summaryPage{{rows: rows(10)}, {failed: true}}, "incomplete", "incomplete", nil, 10},
		{"nothing collected", nil, "incomplete", "incomplete", nil, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := rollupPages(tc.pages)
			if got.Collection != tc.collection || got.CountSemantics != tc.semantics || got.LowerBound != tc.lowerBound {
				t.Fatalf("got %+v", got)
			}
			if (tc.exactTotal == nil) != (got.ExactTotal == nil) ||
				(tc.exactTotal != nil && *tc.exactTotal != *got.ExactTotal) {
				t.Fatalf("exactTotal = %v, want %v", got.ExactTotal, tc.exactTotal)
			}
			if got.Exact != (tc.exactTotal != nil) || got.ScanBudget != 100 {
				t.Fatalf("exact=%v budget=%d", got.Exact, got.ScanBudget)
			}
		})
	}
}

func ptr(v int) *int { return &v }

func TestRC2ClusterSummaryTruncatedAndFailedListsAreNotExact(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	h.dyn.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		list := &unstructured.UnstructuredList{}
		list.SetContinue("more-pages")
		for i := 0; i < 100; i++ {
			obj := unstructured.Unstructured{}
			obj.SetAPIVersion("v1")
			obj.SetKind("Pod")
			obj.SetNamespace("team-a")
			obj.SetName("p" + strings.Repeat("x", i%3) + string(rune('a'+i%26)))
			list.Items = append(list.Items, obj)
		}
		return true, list, nil
	})
	h.dyn.PrependReactor("list", "deployments", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "apps", Resource: "deployments"}, "", nil)
	})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermDeploy},
		tools: []domain.McpTool{domain.McpToolGetClusterSummary},
	})
	resp := h.call(token, domain.McpToolGetClusterSummary, map[string]string{"clusterId": h.clusterID})
	if !resp.OK {
		t.Fatalf("resp %+v", resp)
	}
	var out export.ClusterSummaryResult
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatal(err)
	}
	if out.Coverage.State == "complete" {
		t.Fatal("summary with truncated and failed lists claimed complete coverage")
	}
	var raw map[string]map[string]map[string]any
	_ = json.Unmarshal(resp.Data, &raw)
	for key, want := range map[string]string{"pods": "truncated", "deployments": "incomplete"} {
		r, ok := out.Workloads[key]
		if !ok {
			t.Fatalf("missing %s rollup: %+v", key, out.Workloads)
		}
		if r.Collection != want || r.Exact || r.ExactTotal != nil {
			t.Fatalf("%s rollup = %+v", key, r)
		}
		if v, present := raw["workloads"][key]["exactTotal"]; !present || v != nil {
			t.Fatalf("%s exactTotal must be serialized as null, got %v", key, v)
		}
	}
}

func TestRC2EventSubjectIdentityStates(t *testing.T) {
	for _, tc := range []struct{ resolved, expected, want string }{
		{"", "", "unresolved"},
		{"", "uid-a", "unresolved"},
		{"uid-a", "", "resolved"},
		{"uid-a", "uid-a", "uid_verified"},
	} {
		if got := subjectIdentity(tc.resolved, tc.expected); got != tc.want {
			t.Fatalf("subjectIdentity(%q,%q) = %q want %q", tc.resolved, tc.expected, got, tc.want)
		}
	}
}

var appsDeploymentsGVR = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
