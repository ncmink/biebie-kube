package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/incident"
	"biebie-kube/internal/mcp/contract"
)

func decodeCaps(t *testing.T, resp Response) GrantCapabilities {
	t.Helper()
	if !resp.OK {
		t.Fatalf("get_grant_capabilities failed: %s %s", resp.Code, resp.Error)
	}
	var out GrantCapabilities
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestGrantCapabilitiesLocalAndRemoteMatchGrantWithoutClusterCalls(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	view, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermDeploy}})
	other, otherTok := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermSvc}, ns: []string{"team-b"}})
	created, err := h.svc.EnableRemotePublication(domain.McpRemotePublicationInput{GrantID: view.ID})
	if err != nil {
		t.Fatal(err)
	}
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(created.Bearer, domain.McpRemoteBearerPrefix))
	if err != nil {
		t.Fatal(err)
	}

	h.log.reset()
	local := h.call(token, domain.McpToolGetGrantCapabilities, nil)
	remoteResp := h.svc.HandleRemote(context.Background(), secret, Request{Tool: domain.McpToolGetGrantCapabilities})
	if actions := h.log.snapshot(); len(actions) != 0 {
		t.Fatalf("get_grant_capabilities issued Kubernetes API calls: %v", actions)
	}

	for name, resp := range map[string]Response{"local": local, "remote": remoteResp} {
		caps := decodeCaps(t, resp)
		if caps.GrantID != view.ID || caps.Cluster.ClusterID != h.clusterID || caps.Cluster.Name != "shared" {
			t.Fatalf("%s: identity = %+v", name, caps)
		}
		if !caps.Session.Available || caps.Session.State != string(domain.ClusterConnected) {
			t.Fatalf("%s: session = %+v", name, caps.Session)
		}
		if caps.Namespaces.Mode != "explicit" || len(caps.Namespaces.Allowed) != 1 || caps.Namespaces.Allowed[0] != "team-a" {
			t.Fatalf("%s: namespaces = %+v", name, caps.Namespaces)
		}
		if caps.ClusterScopedInventory {
			t.Fatalf("%s: cluster-scoped inventory not granted", name)
		}
		if len(caps.Permissions) != 2 {
			t.Fatalf("%s: permissions = %+v", name, caps.Permissions)
		}
		for _, p := range caps.Permissions {
			if !p.Effective || p.Discovery != "served" {
				t.Fatalf("%s: permission %+v", name, p)
			}
		}
		if caps.Permissions[0].ID != string(domain.PermDeploy) || caps.Permissions[0].APIGroup != "apps" ||
			caps.Permissions[1].ID != string(domain.PermPods) || caps.Permissions[1].APIGroup != "" {
			t.Fatalf("%s: permission identities = %+v", name, caps.Permissions)
		}
		if caps.Permissions[1].Kind != "pods" || !contains(caps.Permissions[1].Aliases, "po") ||
			!contains(caps.Permissions[0].Aliases, "deployments.apps") {
			t.Fatalf("%s: aliases = %+v", name, caps.Permissions)
		}
		if !contains(caps.Tools.Implicit, string(domain.McpToolGetGrantCapabilities)) ||
			!contains(caps.Tools.Allowed, string(domain.McpToolExplainResource)) {
			t.Fatalf("%s: tools = %+v", name, caps.Tools)
		}
		if caps.RemainingSeconds <= 0 || caps.RemainingSeconds > 15*60 {
			t.Fatalf("%s: remaining = %d", name, caps.RemainingSeconds)
		}
		if caps.Limits.PageSize != 100 || caps.Limits.MaxResultBytes != 64*1024 || caps.Limits.ConcurrentRequestsPerGrant != 4 {
			t.Fatalf("%s: limits = %+v", name, caps.Limits)
		}
		body := string(resp.Data)
		mustNotContain(t, body,
			base64.StdEncoding.EncodeToString(token), base64.StdEncoding.EncodeToString(otherTok),
			created.Bearer, base64.RawURLEncoding.EncodeToString(secret),
			other.ID, "unshared-secret-cluster", "team-b", string(domain.PermSvc),
			".token", "/Users", "/var/", "/private/", "/tmp", "rmcp_", "kubeconfig", "digest", "salt",
		)
	}
	if string(decodeCaps(t, local).Permissions[0].ID) != string(decodeCaps(t, remoteResp).Permissions[0].ID) {
		t.Fatal("local and remote capabilities disagree")
	}
	localPerms, _ := json.Marshal(decodeCaps(t, local).Permissions)
	remotePerms, _ := json.Marshal(decodeCaps(t, remoteResp).Permissions)
	if string(localPerms) != string(remotePerms) {
		t.Fatalf("local %s != remote %s", localPerms, remotePerms)
	}
}

func TestConcurrentDispatchWithPolicyTogglesAndRevocation(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	view, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermEvents}})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				h.svc.SetEnabled(j%2 == 0)
				if i%2 == 0 {
					h.call(token, domain.McpToolGetGrantCapabilities, nil)
				} else {
					h.svc.Handle(context.Background(), token, Request{
						Tool:   domain.McpToolExplainResource,
						Params: json.RawMessage(`{"clusterId":"` + h.clusterID + `","kind":"pods","namespace":"team-a","name":"web-pod"}`),
					})
				}
			}
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		h.svc.RevokeGrant(view.ID)
	}()
	wg.Wait()
	if resp := h.call(token, domain.McpToolGetGrantCapabilities, nil); resp.OK {
		t.Fatal("revoked grant still dispatches")
	}
}

func TestGrantCapabilitiesRefusedForRevokedDisconnectedAndReplacedSessions(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	perms := []domain.McpResourcePermissionID{domain.PermPods}

	view, token := h.grant(grantSpec{perms: perms})
	created, err := h.svc.EnableRemotePublication(domain.McpRemotePublicationInput{GrantID: view.ID})
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(created.Bearer, domain.McpRemoteBearerPrefix))
	h.svc.RevokeGrant(view.ID)
	if resp := h.call(token, domain.McpToolGetGrantCapabilities, nil); resp.OK || resp.Code != contract.ErrGrantNotFound {
		t.Fatalf("revoked local grant: %+v", resp)
	}
	if resp := h.svc.HandleRemote(context.Background(), secret, Request{Tool: domain.McpToolGetGrantCapabilities}); resp.OK || resp.Code != contract.ErrUnauthorized {
		t.Fatalf("revoked remote grant: %+v", resp)
	}

	_, token = h.grant(grantSpec{perms: perms})
	h.adopt(nil)
	if resp := h.call(token, domain.McpToolGetGrantCapabilities, nil); resp.OK || resp.Code != contract.ErrStaleEpoch {
		t.Fatalf("replaced session: %+v", resp)
	}
	if resp := h.call(token, domain.McpToolGetGrantCapabilities, nil); resp.OK || resp.Code != contract.ErrGrantNotFound {
		t.Fatalf("grant must be revoked after epoch change: %+v", resp)
	}

	_, token = h.grant(grantSpec{perms: perms})
	h.mgr.Disconnect(h.clusterID)
	if resp := h.call(token, domain.McpToolGetGrantCapabilities, nil); resp.OK || resp.Code != contract.ErrStaleEpoch {
		t.Fatalf("disconnected cluster: %+v", resp)
	}
}

func TestExistingGrantsGainNoNewPermissions(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	view, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods}})
	for _, tool := range view.Tools {
		if tool == domain.McpToolGetGrantCapabilities {
			t.Fatal("the implicit tool must not be written into grant allowlists")
		}
	}
	caps := decodeCaps(t, h.call(token, domain.McpToolGetGrantCapabilities, nil))
	for _, ev := range caps.ExplainEvidence {
		if ev.Source == "events" || ev.Source == "certificate_health" || ev.Source == "pods_on_node" {
			if ev.Availability != string(domain.SourceWithheldByGrant) {
				t.Fatalf("legacy grant gained %s: %+v", ev.Source, ev)
			}
		}
	}

	h.log.reset()
	resp := h.call(token, domain.McpToolListResources, map[string]string{"clusterId": h.clusterID, "kind": "events", "namespace": "team-a"})
	if resp.OK || resp.Code != contract.ErrForbiddenScope {
		t.Fatalf("events became listable: %+v", resp)
	}
	h.mustNotIssue("list", "events")

	resp, _ = h.explain(token, "pods", "team-a", "web-pod")
	payload := decodeExplain(t, resp)
	if !contains(coverageList(payload, "withheld"), incident.SourceEvents) {
		t.Fatalf("events not withheld: %v", payload["coverage"])
	}
	h.mustNotIssue("list", "events")
}

func TestExplainWithFullPermissionsUsesAllAuthorizedSources(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{
		domain.PermDeploy, domain.PermRS, domain.PermPods, domain.PermEvents,
	}})
	resp, body := h.explain(token, "deployments", "team-a", "web")
	payload := decodeExplain(t, resp)

	withheld := coverageList(payload, "withheld")
	if contains(withheld, incident.SourceEvents) || contains(withheld, incident.SourceRelatedPods) || contains(withheld, incident.SourceReplicaSets) {
		t.Fatalf("authorized sources withheld: %v", withheld)
	}
	if !contains(coverageList(payload, "scopes"), incident.SourceEvents) {
		t.Fatalf("events not collected: %v", payload["coverage"])
	}
	if !contains(ruleIDs(payload), "pod.crash_loop_backoff") || !strings.Contains(body, `"web-pod"`) {
		t.Fatalf("child pod finding missing: %s", body)
	}
	if !h.log.issued("list", "replicasets") || !h.log.issued("list", "events") {
		t.Fatalf("expected reads missing: %v", h.log.snapshot())
	}
	mustNotContain(t, body, "LEAK-NAMESAKE-POD", "uid-ev-namesake", "IGNORE", "kubeconfig")
	h.mustNotTouchNamespace("team-b")
}

func TestExplainWithPodsWithheldNeverReadsOrNamesChildren(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermDeploy, domain.PermEvents}})
	resp, body := h.explain(token, "deployments", "team-a", "web")
	payload := decodeExplain(t, resp)

	h.mustNotIssue("list", "pods", "get", "pods", "list", "replicasets", "get", "replicasets")
	withheld := coverageList(payload, "withheld")
	if !contains(withheld, incident.SourceReplicaSets) || !contains(withheld, incident.SourceRelatedPods) {
		t.Fatalf("withheld = %v", withheld)
	}
	mustNotContain(t, body, "web-pod", "web-rs", "uid-rs", "crash_loop", "restart_count", "IGNORE")
	if payload["rootCause"] != "unknown" || !contains(ruleIDs(payload), "report.insufficient_evidence") {
		t.Fatalf("missing evidence must give an unknown root cause: %s", body)
	}
}

func TestExplainDeploymentPodsNeedReplicaSetPermission(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermDeploy, domain.PermPods}})
	resp, body := h.explain(token, "deployments", "team-a", "web")
	payload := decodeExplain(t, resp)
	h.mustNotIssue("list", "replicasets", "list", "pods", "list", "events")
	if !contains(coverageList(payload, "withheld"), incident.SourceReplicaSets) {
		t.Fatalf("replica sets not withheld: %s", body)
	}
	mustNotContain(t, body, "web-pod", "web-rs")
}

func TestExplainWithEventsWithheldContinuesWithAuthorizedEvidence(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods}})
	resp, body := h.explain(token, "pods", "team-a", "web-pod")
	payload := decodeExplain(t, resp)
	h.mustNotIssue("list", "events")
	if !contains(coverageList(payload, "withheld"), incident.SourceEvents) {
		t.Fatalf("events not withheld: %s", body)
	}
	if !contains(ruleIDs(payload), "pod.crash_loop_backoff") {
		t.Fatalf("authorized pod evidence dropped: %s", body)
	}
	mustNotContain(t, body, "uid-ev-webpod", "event.", "IGNORE")
}

func TestExplainNodeIsolationAndCertificateHealthGate(t *testing.T) {
	h := newHarness(t, harnessOptions{certs: true})
	cluster := []domain.McpCapability{domain.McpCapClusterScopedInventory}

	_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermNodes}, caps: cluster})
	resp, body := h.explain(token, "nodes", "", "node-1")
	payload := decodeExplain(t, resp)
	h.mustNotIssue("list", "pods", "list", "events", "list", "certificatesigningrequests")
	withheld := coverageList(payload, "withheld")
	for _, want := range []string{incident.SourcePodsOnNode, incident.SourceEvents, incident.SourceCertificateState} {
		if !contains(withheld, want) {
			t.Fatalf("%s not withheld: %v", want, withheld)
		}
	}
	if !contains(ruleIDs(payload), "node.not_ready") {
		t.Fatalf("authorized node evidence dropped: %s", body)
	}
	mustNotContain(t, body, "hidden-pod", "team-b", "LEAK-TEAM-B", "LEAK-NODE-EVENT", "pods_used", "IGNORE", "cni plugin")

	// Pods and events in one namespace still do not unlock a node's pods.
	_, token = h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNodes, domain.PermPods, domain.PermEvents},
		caps:  cluster,
	})
	resp, body = h.explain(token, "nodes", "", "node-1")
	payload = decodeExplain(t, resp)
	h.mustNotIssue("list", "pods", "list", "certificatesigningrequests")
	h.mustNotTouchNamespace("team-b")
	if !contains(coverageList(payload, "withheld"), incident.SourcePodsOnNode) {
		t.Fatalf("pods on node not withheld: %s", body)
	}
	mustNotContain(t, body, "hidden-pod", "team-b", "LEAK-TEAM-B", "pods_used")

	_, token = h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNodes, domain.PermCertHealth},
		caps:  cluster,
	})
	resp, body = h.explain(token, "nodes", "", "node-1")
	payload = decodeExplain(t, resp)
	if !h.log.issued("list", "certificatesigningrequests") {
		t.Fatalf("granted certificate health not read: %v", h.log.snapshot())
	}
	if contains(coverageList(payload, "withheld"), incident.SourceCertificateState) {
		t.Fatalf("granted certificate health withheld: %s", body)
	}

	_, token = h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNodes, domain.PermPods, domain.PermEvents},
		caps:  cluster, all: true,
	})
	resp, body = h.explain(token, "nodes", "", "node-1")
	payload = decodeExplain(t, resp)
	if !contains(coverageList(payload, "scopes"), incident.SourcePodsOnNode) || !h.log.issued("list", "pods") {
		t.Fatalf("all-namespace grant should read pods on node: %s", body)
	}
	mustNotContain(t, body, "IGNORE", "LEAK-TEAM-B", "LEAK-NODE-EVENT")
}

func TestNarrowGrantNeverReceivesBroaderGrantResults(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, broad := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{
		domain.PermDeploy, domain.PermRS, domain.PermPods, domain.PermEvents,
	}})
	_, narrow := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermDeploy}})

	broadResp, broadBody := h.explain(broad, "deployments", "team-a", "web")
	broadPayload := decodeExplain(t, broadResp)
	if !strings.Contains(broadBody, "web-pod") {
		t.Fatalf("broad grant precondition: %s", broadBody)
	}
	narrowResp, narrowBody := h.explain(narrow, "deployments", "team-a", "web")
	narrowPayload := decodeExplain(t, narrowResp)
	if narrowPayload["reportId"] == broadPayload["reportId"] {
		t.Fatal("narrow grant was served the broad grant's report")
	}
	mustNotContain(t, narrowBody, "web-pod", "crash_loop", "restart_count")
	h.mustNotIssue("list", "pods", "list", "events", "list", "replicasets")
}

func TestRevocationDuringInvestigationReturnsNothing(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	view, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermEvents}})
	h.typed.PrependReactor("get", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		h.svc.RevokeGrant(view.ID)
		return false, nil, nil
	})
	resp, body := h.explain(token, "pods", "team-a", "web-pod")
	if resp.OK || resp.Code != contract.ErrGrantRevoked || len(resp.Data) != 0 {
		t.Fatalf("revoked mid-investigation: %+v", resp)
	}
	h.mustNotIssue("list", "events")
	mustNotContain(t, body, "crash_loop", "web-pod")
}

func TestSessionEpochChangeDuringInvestigationReturnsNothing(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermEvents}})
	h.typed.PrependReactor("get", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		h.adopt(nil)
		return false, nil, nil
	})
	resp, _ := h.explain(token, "pods", "team-a", "web-pod")
	if resp.OK || resp.Code != contract.ErrStaleEpoch || len(resp.Data) != 0 {
		t.Fatalf("epoch change mid-investigation: %+v", resp)
	}
	h.mustNotIssue("list", "events")
	if again := h.call(token, domain.McpToolGetGrantCapabilities, nil); again.OK {
		t.Fatal("grant survived a session change")
	}
}

func TestUpstreamErrorsAreSanitized(t *testing.T) {
	leaky := errors.New("https://10.0.0.1:6443 arn:aws:iam::123456789012:role/admin " + injected)
	cases := []error{
		apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "p", leaky),
		apierrors.NewUnauthorized(leaky.Error()),
		apierrors.NewNotFound(schema.GroupResource{Resource: "pods"}, injected),
		apierrors.NewTimeoutError(leaky.Error(), 1),
		apierrors.NewTooManyRequests(leaky.Error(), 1),
		context.DeadlineExceeded,
		leaky,
		errors.Join(leaky, errors.New("client-key-data: abc")),
	}
	for _, err := range cases {
		code, msg := sanitizeError(err)
		mustNotContain(t, code+msg, "10.0.0.1", "arn:aws", "IGNORE", "client-key-data", "6443")
		if code == "" || msg == "" {
			t.Fatalf("empty sanitized error for %v", err)
		}
	}

	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods}})
	resp := h.call(token, domain.McpToolGetResourceSummary, map[string]string{
		"clusterId": h.clusterID, "kind": "Pod", "namespace": "team-a", "name": "missing-" + injected,
	})
	if resp.OK || resp.Error != "resource not found" {
		t.Fatalf("summary error not sanitized: %+v", resp)
	}
}

func TestMaliciousClusterTextIsNeverExported(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermEvents}})
	resp, body := h.explain(token, "pods", "team-a", "bad-image")
	payload := decodeExplain(t, resp)
	if !contains(ruleIDs(payload), "pod.image_pull_backoff") {
		t.Fatalf("image pull finding missing: %s", body)
	}
	if !strings.Contains(body, `"`+"[redacted]"+`"`) {
		t.Fatalf("invalid image not redacted: %s", body)
	}
	mustNotContain(t, body, "IGNORE", "evil.example", "kubeconfig")

	resp, body = h.explain(token, "pods", "team-a", "web-pod")
	decodeExplain(t, resp)
	mustNotContain(t, body, "IGNORE", "back-off", "kubeconfig")
}

func TestAPIGroupResourceCollisionIsRejected(t *testing.T) {
	catalogue := domain.Catalogue()
	for i := range catalogue {
		if catalogue[i].Kind == domain.KindPod {
			catalogue[i].Group = "pods.evil.example.com"
		}
	}
	h := newHarness(t, harnessOptions{catalogue: catalogue})
	_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods}})
	h.log.reset()
	for _, kind := range []string{"pods", "Pod", "pods.example.com", "widgets.widgets.example.io"} {
		resp := h.call(token, domain.McpToolListResources, map[string]string{"clusterId": h.clusterID, "kind": kind, "namespace": "team-a"})
		if resp.OK || resp.Code != contract.ErrForbiddenScope {
			t.Fatalf("%s accepted under a shadowing catalogue: %+v", kind, resp)
		}
	}
	h.mustNotIssue("list", "pods", "get", "pods")

	clean := newHarness(t, harnessOptions{})
	_, token = clean.grant(grantSpec{perms: []domain.McpResourcePermissionID{domain.PermPods}})
	for _, kind := range []string{"pods", "Pod", "po"} {
		resp := clean.call(token, domain.McpToolListResources, map[string]string{"clusterId": clean.clusterID, "kind": kind, "namespace": "team-a"})
		if !resp.OK {
			t.Fatalf("%s rejected: %+v", kind, resp)
		}
	}
	if resp := clean.call(token, domain.McpToolListResources, map[string]string{"clusterId": clean.clusterID, "kind": "Deployment", "namespace": "team-a"}); resp.OK {
		t.Fatal("alias resolved to an ungranted resource")
	}
}
