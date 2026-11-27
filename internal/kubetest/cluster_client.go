package kubetest

import (
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/discovery"
	discoveryfake "k8s.io/client-go/discovery/fake"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"

	"biebie-kube/internal/kube"
)

// ClusterClient builds a kube.ClusterClient backed by fake clients.
func ClusterClient(cs kubernetes.Interface, dyn dynamic.Interface, disco discovery.DiscoveryInterface) *kube.ClusterClient {
	if cs == nil {
		cs = fake.NewSimpleClientset()
	}
	if dyn == nil {
		dyn = dynamicfake.NewSimpleDynamicClient(runtime.NewScheme())
	}
	if disco == nil {
		disco = &discoveryfake.FakeDiscovery{}
	}
	return &kube.ClusterClient{
		RESTConfig:      &rest.Config{Host: "https://test"},
		Clientset:       cs,
		Dynamic:         dyn,
		Discovery:       disco,
		StreamClientset: cs,
		StreamDynamic:   dyn,
		ServerVersion:   "v1.30.0",
	}
}