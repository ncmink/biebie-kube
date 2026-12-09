package mcp

import (
	"encoding/json"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	k8stesting "k8s.io/client-go/testing"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/export"
)

func pendingPod(name, node string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "team-a", UID: types.UID("uid-pending-" + name)},
		Spec:       corev1.PodSpec{NodeName: node, Containers: []corev1.Container{{Name: "c", Image: "app:1"}}},
		Status:     corev1.PodStatus{Phase: corev1.PodPending},
	}
}

var capacityNode = &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-a"}, Status: corev1.NodeStatus{
	Allocatable: corev1.ResourceList{
		corev1.ResourceCPU:    resource.MustParse("4"),
		corev1.ResourceMemory: resource.MustParse("8Gi"),
		corev1.ResourcePods:   resource.MustParse("110"),
	},
}}

func capacitySource(t *testing.T, resp Response) (string, export.ExplainPayload) {
	t.Helper()
	if !resp.OK {
		t.Fatalf("explain: %+v", resp)
	}
	var out export.ExplainPayload
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatal(err)
	}
	for _, src := range out.Coverage.Sources {
		if src.Source == "Node capacity" {
			return src.Availability, out
		}
	}
	return "", out
}

func TestRC3EventTypeSurvivesEndToEnd(t *testing.T) {
	event := func(name, typ, msg string) *corev1.Event {
		return &corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: name, Namespace: "team-a", UID: types.UID("uid-" + name)},
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "web-pod", Namespace: "team-a", UID: "uid-web-pod"},
			Type:           typ, Reason: "BackOff", Message: msg, Count: 3,
		}
	}
	h := newHarness(t, harnessOptions{extraObjects: []runtime.Object{
		event("pull-backoff", "Normal", "Back-off pulling image"),
		event("restart-backoff", "Warning", "Back-off restarting failed container"),
	}})
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermEventsRead},
		tools: []domain.McpTool{domain.McpToolGetResourceEvents},
	})
	resp := h.call(token, domain.McpToolGetResourceEvents, map[string]string{
		"clusterId": h.clusterID, "kind": "pods", "namespace": "team-a", "name": "web-pod",
	})
	if !resp.OK {
		t.Fatalf("resp %+v", resp)
	}
	var out export.EventsResult
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{"uid-pull-backoff": {"Normal", "info"}, "uid-restart-backoff": {"Warning", "warning"}}
	seen := 0
	for _, e := range out.Items {
		w, ok := want[e.UID]
		if !ok {
			continue
		}
		seen++
		if e.EventType != w[0] || e.OperationalSeverity != w[1] || e.ActiveFailure != "not_established" {
			t.Fatalf("event %s = %+v", e.UID, e)
		}
	}
	if seen != 2 {
		t.Fatalf("expected both BackOff events, got %+v", out.Items)
	}
}

func TestRC3ExplainPendingPodCapacityCoverage(t *testing.T) {
	capacityPerms := []domain.McpResourcePermissionID{domain.PermPods, domain.PermNodeCapacity, domain.PermNodes}
	inventory := []domain.McpCapability{domain.McpCapClusterScopedInventory}
	cases := []struct {
		name     string
		pod      *corev1.Pod
		perms    []domain.McpResourcePermissionID
		caps     []domain.McpCapability
		reactor  func(h *harness)
		want     string
		coverage string
		withheld bool
		listed   bool
	}{
		{name: "unbound, capacity authorized", pod: pendingPod("unbound", ""), perms: append(capacityPerms, domain.PermEvents), caps: inventory,
			want: "available", coverage: "complete", listed: true},
		{name: "unbound, capacity not granted", pod: pendingPod("unbound", ""), perms: []domain.McpResourcePermissionID{domain.PermPods},
			want: "withheld_by_grant", coverage: "partial", withheld: true},
		{name: "unbound, nodes.capacity without nodes.nodes", pod: pendingPod("unbound", ""),
			perms: []domain.McpResourcePermissionID{domain.PermPods, domain.PermNodeCapacity}, caps: inventory,
			want: "withheld_by_grant", coverage: "partial", withheld: true},
		{name: "bound to a node", pod: pendingPod("bound", "node-a"), perms: capacityPerms, caps: inventory,
			want: "not_applicable"},
		{name: "unbound, accounting incomplete", pod: pendingPod("unbound", ""), perms: capacityPerms, caps: inventory,
			reactor: func(h *harness) {
				h.typed.PrependReactor("list", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
					if a.GetNamespace() != "" {
						return false, nil, nil
					}
					list := &corev1.PodList{ListMeta: metav1.ListMeta{Continue: "more"}}
					for i := 0; i < 5000; i++ {
						list.Items = append(list.Items, corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("p%d", i), Namespace: "x"}})
					}
					return true, list, nil
				})
			},
			want: "partial", coverage: "partial", listed: true},
		{name: "unbound, node list API fails", pod: pendingPod("unbound", ""), perms: capacityPerms, caps: inventory,
			reactor: func(h *harness) {
				h.typed.PrependReactor("list", "nodes", func(k8stesting.Action) (bool, runtime.Object, error) {
					return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "nodes"}, "", nil)
				})
			},
			want: "unavailable", coverage: "partial"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, harnessOptions{extraObjects: []runtime.Object{capacityNode.DeepCopy(), tc.pod}})
			if tc.reactor != nil {
				tc.reactor(h)
			}
			_, token := h.grant(grantSpec{
				perms: tc.perms, caps: tc.caps, ns: []string{"team-a"},
				tools: []domain.McpTool{domain.McpToolExplainResource},
			})
			resp, _ := h.explain(token, "pods", "team-a", tc.pod.Name)
			got, out := capacitySource(t, resp)
			if got != tc.want {
				t.Fatalf("Node capacity = %q want %q (sources %+v)", got, tc.want, out.Coverage.Sources)
			}
			if tc.coverage != "" && out.Coverage.State != tc.coverage {
				t.Fatalf("coverage = %q want %q", out.Coverage.State, tc.coverage)
			}
			inWithheld := false
			for _, w := range out.Coverage.Withheld {
				inWithheld = inWithheld || w == "Node capacity"
			}
			if inWithheld != tc.withheld {
				t.Fatalf("withheld list %v, want Node capacity withheld=%v", out.Coverage.Withheld, tc.withheld)
			}
			if !tc.listed {
				h.mustNotIssue("list", "nodes")
			} else if !h.log.issued("list", "nodes") {
				t.Fatalf("capacity was reported without listing nodes: %v", h.log.snapshot())
			}
			// Capacity uses the get_node_capacity reads, never Overview.
			h.mustNotIssue("list", "namespaces")
		})
	}
}

func podMetricsAvailability(t *testing.T, resp Response) string {
	t.Helper()
	var out export.ExplainPayload
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatal(err)
	}
	for _, src := range out.Coverage.Sources {
		if src.Source == "Pod metrics" {
			return src.Availability
		}
	}
	return ""
}

func TestRC3ExplainDeploymentPodMetricsAuthorization(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	t.Run("metrics granted is not withheld_by_grant", func(t *testing.T) {
		_, token := h.grant(grantSpec{perms: []domain.McpResourcePermissionID{
			domain.PermDeploy, domain.PermRS, domain.PermPods, domain.PermEvents, domain.PermMetrics,
		}})
		resp, _ := h.explain(token, "deployments", "team-a", "web")
		if !resp.OK {
			t.Fatalf("explain: %+v", resp)
		}
		avail := podMetricsAvailability(t, resp)
		if avail == "withheld_by_grant" {
			t.Fatal("authorized pod metrics must not be withheld_by_grant")
		}
		if avail != "available" && avail != "metrics_unavailable" && avail != "partial" {
			t.Fatalf("unexpected availability %q", avail)
		}
	})
	t.Run("metrics not granted stays withheld", func(t *testing.T) {
		h2 := newHarness(t, harnessOptions{})
		_, token := h2.grant(grantSpec{perms: []domain.McpResourcePermissionID{
			domain.PermDeploy, domain.PermRS, domain.PermPods, domain.PermEvents,
		}})
		resp, _ := h2.explain(token, "deployments", "team-a", "web")
		if podMetricsAvailability(t, resp) != "withheld_by_grant" {
			t.Fatalf("metrics without permission should be withheld")
		}
	})
}

func TestRC3ListResourcesCoverageVersusCollectionComplete(t *testing.T) {
	var extra []runtime.Object
	extra = append(extra, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-b", UID: "uid-team-b"}})
	for i := 0; i < 4; i++ {
		name := fmt.Sprintf("extra-ns-%d", i)
		extra = append(extra, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name, UID: types.UID("uid-" + name)}})
	}
	h := newHarness(t, harnessOptions{extraObjects: extra})
	nsList := []string{"team-a", "team-b"}
	for i := 0; i < 4; i++ {
		nsList = append(nsList, fmt.Sprintf("extra-ns-%d", i))
	}
	_, token := h.grant(grantSpec{
		perms: []domain.McpResourcePermissionID{domain.PermNamespaces},
		caps:  []domain.McpCapability{domain.McpCapClusterScopedInventory},
		ns:    nsList,
	})
	resp := h.call(token, domain.McpToolListResources, map[string]any{
		"clusterId": h.clusterID, "kind": "namespaces", "limit": 1,
	})
	if !resp.OK {
		t.Fatalf("list: %+v", resp)
	}
	page := decodeList(t, resp)
	if page.Coverage != "complete" {
		t.Fatalf("page coverage = %q want complete", page.Coverage)
	}
	if !page.Truncated || page.CollectionComplete {
		t.Fatalf("truncated=%v collectionComplete=%v", page.Truncated, page.CollectionComplete)
	}
	if page.NextCursor == "" {
		t.Fatal("missing next cursor")
	}
}
