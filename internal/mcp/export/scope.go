package export

import (
	"sort"

	"biebie-kube/internal/domain"
)

// ResolvedRef is a verified canonical target identity returned by ProjectionScope.
type ResolvedRef struct {
	Kind     domain.Kind
	APIGroup string
}

// ProjectionScope gates identifiable cross-resource references during summary
// projection. A zero ProjectionScope denies every cross-resource reference by
// default, so callers without an authorization context never leak related names.
type ProjectionScope struct {
	// AllowKind reports whether target kind in namespace ("" for cluster-scoped
	// kinds) is authorized by the grant and served at the approved GVR.
	AllowKind func(kind domain.Kind, namespace string) bool

	// ResolveControllerRef authorizes an OwnerReference or HPA scaleTargetRef
	// (where apiVersion is mandatory) in namespace.
	ResolveControllerRef func(apiVersion, kindName, namespace string) (ResolvedRef, bool)

	// ResolveObjectRef authorizes a corev1.ObjectReference (where Kubernetes may
	// omit apiVersion on core v1 objects) in namespace.
	ResolveObjectRef func(apiVersion, kindName, namespace string) (ResolvedRef, bool)
}

func (s ProjectionScope) allowKind(kind domain.Kind, namespace string) bool {
	return s.AllowKind != nil && s.AllowKind(kind, namespace)
}

func (s ProjectionScope) resolveController(apiVersion, kindName, namespace string) (ResolvedRef, bool) {
	if s.ResolveControllerRef == nil {
		return ResolvedRef{}, false
	}
	return s.ResolveControllerRef(apiVersion, kindName, namespace)
}

func (s ProjectionScope) resolveObject(apiVersion, kindName, namespace string) (ResolvedRef, bool) {
	if s.ResolveObjectRef == nil {
		return ResolvedRef{}, false
	}
	return s.ResolveObjectRef(apiVersion, kindName, namespace)
}

type withheldSet map[string]struct{}

func (w *withheldSet) add(field string) {
	if *w == nil {
		*w = make(withheldSet)
	}
	(*w)[field] = struct{}{}
}

func (w withheldSet) sorted() []string {
	if len(w) == 0 {
		return nil
	}
	out := make([]string, 0, len(w))
	for k := range w {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
