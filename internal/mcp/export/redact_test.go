package export

import (
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
)

func TestSummaryOmitsPrivateKeyMarkers(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "p", Namespace: "ns", UID: "u1",
			Annotations: map[string]string{"note": "BEGIN RSA PRIVATE KEY"},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	obj, err := toUnstructured(pod)
	if err != nil {
		t.Fatal(err)
	}
	info := domain.KindInfo{Kind: domain.KindPod, Version: "v1", Resource: "pods", Namespaced: true}
	sum := SummaryFromObject(info, obj)
	body, err := json.Marshal(sum)
	if err != nil {
		t.Fatal(err)
	}
	if ContainsSyntheticCredential(string(body)) {
		t.Fatal("summary must not echo credential markers from annotations")
	}
}

func toUnstructured(pod *corev1.Pod) (*unstructured.Unstructured, error) {
	raw, err := json.Marshal(pod)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &unstructured.Unstructured{Object: m}, nil
}