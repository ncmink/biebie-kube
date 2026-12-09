package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/contract"
	"biebie-kube/internal/mcp/export"
	"biebie-kube/internal/mcp/tools"
)

// The contract matrix runs every applicable combination through the real
// dispatch path with the shared harness; it adds no authorization logic.

var matrixPerms = []domain.McpResourcePermissionID{
	domain.PermPods, domain.PermDeploy, domain.PermRS, domain.PermEvents, domain.PermEventsRead,
	domain.PermMetrics, domain.PermNodeCapacity, domain.PermNodes, domain.PermCertHealthRead,
	domain.PermGitOpsArgoCD, domain.PermGitOpsDrift,
}

func matrixGrant(h *harness) (domain.McpGrant, []byte) {
	return h.grant(grantSpec{
		perms: matrixPerms,
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		ns:    []string{"team-a"},
		tools: append([]domain.McpTool(nil), tools.Names...),
	})
}

// subjectTools accept a single subject reference with optional expectedUid.
var subjectTools = []domain.McpTool{
	domain.McpToolGetResourceSummary, domain.McpToolExplainResource, domain.McpToolGetRelatedResources,
	domain.McpToolGetResourceEvents, domain.McpToolGetGitopsStatus, domain.McpToolGetGitopsDrift,
}

func subjectRef(h *harness, kind, ns, name string, uid *string) map[string]string {
	p := map[string]string{"clusterId": h.clusterID, "kind": kind, "namespace": ns, "name": name}
	if uid != nil {
		p["expectedUid"] = *uid
	}
	return p
}

func strp(s string) *string { return &s }

func TestRC3ContractMatrixSubjectIdentityAndExistence(t *testing.T) {
	for _, tool := range subjectTools {
		t.Run(string(tool), func(t *testing.T) {
			cases := []struct {
				name string
				ns   string
				obj  string
				kind string
				uid  *string
				code string // "" means success
			}{
				{"uid omitted", "team-a", "web", "deployments", nil, ""},
				{"uid empty string equals omitted", "team-a", "web", "deployments", strp(""), ""},
				{"uid matches", "team-a", "web", "deployments", strp("uid-deploy"), ""},
				{"uid mismatched", "team-a", "web", "deployments", strp("uid-other"), contract.ErrResourceIdentityMismatch},
				{"authorized subject missing", "team-a", "ghost", "deployments", nil, contract.ErrNotFound},
				{"missing wins over uid", "team-a", "ghost", "deployments", strp("uid-deploy"), contract.ErrNotFound},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					h := newHarness(t, harnessOptions{})
					_, token := matrixGrant(h)
					h.log.reset()
					resp := h.call(token, tool, subjectRef(h, tc.kind, tc.ns, tc.obj, tc.uid))
					if tc.code == "" {
						if !resp.OK {
							t.Fatalf("resp %+v", resp)
						}
						if !strings.Contains(string(resp.Data), `"uid-deploy"`) {
							t.Fatalf("resolved subject uid not exported: %s", resp.Data)
						}
						return
					}
					if resp.OK || resp.Code != tc.code || len(resp.Data) != 0 {
						t.Fatalf("resp %+v, want %s", resp, tc.code)
					}
					if tool == domain.McpToolGetGitopsDrift || tool == domain.McpToolGetGitopsStatus {
						for _, a := range h.log.snapshot() {
							if strings.Contains(a, "applications") {
								t.Fatalf("ownership lookup ran for a rejected subject: %v", h.log.snapshot())
							}
						}
					}
				})
			}

			t.Run("denied namespace does not disclose existence", func(t *testing.T) {
				h := newHarness(t, harnessOptions{})
				_, token := matrixGrant(h)
				existing := h.call(token, tool, subjectRef(h, "pods", "team-b", "hidden-pod", nil))
				missing := h.call(token, tool, subjectRef(h, "pods", "team-b", "no-such-pod", nil))
				if existing.OK || existing.Code != missing.Code || existing.Error != missing.Error {
					t.Fatalf("existing %+v vs missing %+v", existing, missing)
				}
				if existing.Code != contract.ErrForbiddenScope {
					t.Fatalf("denied subject = %+v, want forbidden_scope", existing)
				}
				h.mustNotTouchNamespace("team-b")
			})
		})
	}
}

func TestRC3ContractMatrixGrantLifecycleAcrossAllTools(t *testing.T) {
	args := func(h *harness, tool domain.McpTool) any {
		switch tool {
		case domain.McpToolGetGrantCapabilities, domain.McpToolListSharedClusters:
			return nil
		case domain.McpToolListResources, domain.McpToolGetResourceMetrics:
			return map[string]string{"clusterId": h.clusterID, "kind": "pods", "namespace": "team-a"}
		case domain.McpToolGetClusterSummary, domain.McpToolGetNodeCapacity, domain.McpToolGetCertificateHealth:
			return map[string]string{"clusterId": h.clusterID}
		default:
			return subjectRef(h, "deployments", "team-a", "web", nil)
		}
	}
	if len(tools.Names) != 13 {
		t.Fatalf("matrix expects the frozen 13 tools, got %d", len(tools.Names))
	}
	for _, tool := range tools.Names {
		t.Run(string(tool), func(t *testing.T) {
			h := newHarness(t, harnessOptions{})
			view, token := matrixGrant(h)
			h.svc.RevokeGrant(view.ID)
			if resp := h.call(token, tool, args(h, tool)); resp.OK || resp.Code != contract.ErrGrantNotFound || len(resp.Data) != 0 {
				t.Fatalf("revoked: %+v", resp)
			}

			_, token = matrixGrant(h)
			h.adopt(nil)
			if resp := h.call(token, tool, args(h, tool)); resp.OK || resp.Code != contract.ErrStaleEpoch || len(resp.Data) != 0 {
				t.Fatalf("session replaced: %+v", resp)
			}
		})
	}
}

func TestRC3ContractMatrixUpstreamErrorsStayDistinct(t *testing.T) {
	forbidden := func(h *harness) {
		h.dyn.PrependReactor("get", "deployments", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "apps", Resource: "deployments"}, "web", nil)
		})
	}
	for _, tool := range []domain.McpTool{domain.McpToolGetResourceSummary, domain.McpToolGetGitopsDrift, domain.McpToolGetGitopsStatus} {
		t.Run(string(tool), func(t *testing.T) {
			h := newHarness(t, harnessOptions{})
			_, token := matrixGrant(h)
			forbidden(h)
			if resp := h.call(token, tool, webRef(h, "")); resp.OK || resp.Code != contract.ErrUpstreamForbidden {
				t.Fatalf("RBAC: %+v", resp)
			}

			h2 := newHarness(t, harnessOptions{})
			_, token2 := matrixGrant(h2)
			raw, _ := json.Marshal(webRef(h2, ""))
			canceled, cancel := context.WithCancel(context.Background())
			cancel()
			if resp := h2.svc.Handle(canceled, token2, Request{Tool: tool, Params: raw}); resp.OK || resp.Code != contract.ErrCanceled {
				t.Fatalf("canceled: %+v", resp)
			}
			expired, cancel2 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			defer cancel2()
			if resp := h2.svc.Handle(expired, token2, Request{Tool: tool, Params: raw}); resp.OK || resp.Code != contract.ErrTimeout {
				t.Fatalf("timeout: %+v", resp)
			}
		})
	}
	for err, want := range map[error]string{
		apierrors.NewNotFound(schema.GroupResource{Resource: "pods"}, "x"):       contract.ErrNotFound,
		apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "x", nil): contract.ErrUpstreamForbidden,
		apierrors.NewTimeoutError("slow", 1):                                     contract.ErrTimeout,
		context.Canceled:                                                         contract.ErrCanceled,
		apierrors.NewInternalError(errSentinel("https://10.0.0.1:6443 leaked")):  contract.ErrPartial,
	} {
		code, msg := sanitizeError(err)
		if code != want || strings.Contains(msg, "10.0.0.1") {
			t.Fatalf("sanitizeError(%v) = %q %q, want %q", err, code, msg, want)
		}
	}
}

type errSentinel string

func (e errSentinel) Error() string { return string(e) }

func TestRC3ContractMatrixLocalAndHTTPParity(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	view, token := matrixGrant(h)
	pub, err := h.svc.EnableRemotePublication(domain.McpRemotePublicationInput{GrantID: view.ID})
	if err != nil {
		t.Fatal(err)
	}
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(pub.Bearer, domain.McpRemoteBearerPrefix))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tool   domain.McpTool
		params map[string]string
		code   string
	}{
		{domain.McpToolGetGitopsDrift, subjectRef(h, "deployments", "team-a", "web", nil), ""},
		{domain.McpToolGetGitopsDrift, subjectRef(h, "deployments", "team-a", "ghost", nil), contract.ErrNotFound},
		{domain.McpToolGetGitopsDrift, subjectRef(h, "deployments", "team-a", "web", strp("uid-other")), contract.ErrResourceIdentityMismatch},
		{domain.McpToolGetResourceSummary, subjectRef(h, "pods", "team-b", "hidden-pod", nil), contract.ErrForbiddenScope},
		{domain.McpToolGetGitopsStatus, subjectRef(h, "deployments", "team-a", "ghost", nil), contract.ErrNotFound},
	} {
		raw, _ := json.Marshal(tc.params)
		local := h.svc.Handle(context.Background(), token, Request{Tool: tc.tool, Params: raw})
		remote := h.svc.HandleRemote(context.Background(), secret, Request{Tool: tc.tool, Params: raw})
		if local.OK != remote.OK || local.Code != remote.Code || local.Error != remote.Error {
			t.Fatalf("%s %v: local %+v remote %+v", tc.tool, tc.params, local, remote)
		}
		if tc.code == "" && !local.OK || tc.code != "" && local.Code != tc.code {
			t.Fatalf("%s %v: %+v want %q", tc.tool, tc.params, local, tc.code)
		}
	}
}

func TestRC3SummaryBudgetDescribesActualScope(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spec  grantSpec
		scope string
		lists int
	}{
		{"explicit namespaces", grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods}, ns: []string{"team-a", "team-b"}}, "per_namespace", 2},
		{"all namespaces", grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods}, all: true}, "cluster_wide", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, harnessOptions{})
			tc.spec.tools = []domain.McpTool{domain.McpToolGetClusterSummary}
			_, token := h.grant(tc.spec)
			resp := h.call(token, domain.McpToolGetClusterSummary, map[string]string{"clusterId": h.clusterID})
			if !resp.OK {
				t.Fatalf("resp %+v", resp)
			}
			var out export.ClusterSummaryResult
			if err := json.Unmarshal(resp.Data, &out); err != nil {
				t.Fatal(err)
			}
			b := out.Workloads["pods"].Budget
			if b.Scope != tc.scope || b.Lists != tc.lists || b.LimitPerList != 100 || b.MaxObjects != 100*tc.lists {
				t.Fatalf("budget = %+v", b)
			}
			if out.Workloads["pods"].ScanBudget != 100 {
				t.Fatalf("compat field changed: %+v", out.Workloads["pods"])
			}
		})
	}
}
