// Package kubetest supports fake Kubernetes clients and action recording in tests.
package kubetest

import (
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"k8s.io/client-go/kubernetes/fake"
)

// ActionLog records client actions through a fake clientset reactor.
type ActionLog struct {
	Actions []k8stesting.Action
}

// Track is a reactor that records and passes through.
func (l *ActionLog) Track(action k8stesting.Action) (bool, runtime.Object, error) {
	l.Actions = append(l.Actions, action)
	return false, nil, nil
}

// Clientset returns a fake clientset that records every action on log.
func Clientset(log *ActionLog, objects ...runtime.Object) *fake.Clientset {
	cs := fake.NewClientset(objects...)
	if log != nil {
		cs.PrependReactor("*", "*", log.Track)
	}
	return cs
}

// AssertReadOnly fails the test if any recorded action is not get, list, or watch.
func AssertReadOnly(t interface {
	Helper()
	Fatalf(string, ...any)
}, actions []k8stesting.Action) {
	t.Helper()
	for _, a := range actions {
		verb := a.GetVerb()
		if verb != "get" && verb != "list" && verb != "watch" {
			t.Fatalf("non-read action %s %s/%s", verb, a.GetResource().Resource, a.GetSubresource())
		}
	}
}