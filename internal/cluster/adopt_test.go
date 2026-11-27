package cluster

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/kubetest"
)

func TestAdoptConnectedSessionWiresClientAndEpoch(t *testing.T) {
	repo := newRepo(t)
	cluster := addCluster(t, repo, domain.ClusterInput{
		Name: "test", KubeconfigRef: "k1", ContextName: "c1",
	}, "https://127.0.0.1:6443")

	var log kubetest.ActionLog
	cs := kubetest.Clientset(&log,
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default"}},
	)
	client := kubetest.ClusterClient(cs, nil, nil)

	manager := NewManager(repo, stubResolver{}, nil, nil, &recorder{})
	sess, err := manager.AdoptConnectedSession(AdoptInput{
		ClusterID:   cluster.ID,
		Client:      client,
		Namespace:   "default",
		Namespaces:  []string{"default"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sess.State != domain.ClusterConnected {
		t.Fatalf("state = %s", sess.State)
	}
	if sess.SessionEpoch == "" {
		t.Fatal("missing session epoch")
	}
	got, err := manager.Client(cluster.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Clientset != cs {
		t.Fatal("client not wired")
	}
	_ = log.Actions
	if manager.SessionEpoch(cluster.ID) != sess.SessionEpoch {
		t.Fatal("epoch mismatch")
	}
}