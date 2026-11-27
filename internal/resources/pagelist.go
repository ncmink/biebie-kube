package resources

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/kube"
)

// PageListOptions bounds a single list call without starting a table watch.
type PageListOptions struct {
	Namespace string
	Limit     int64
	Continue  string
}

// PageList returns one API page for MCP and other read-only exporters.
func (s *Service) PageList(
	ctx context.Context,
	clusterID string,
	kind domain.Kind,
	opts PageListOptions,
) ([]*unstructured.Unstructured, string, error) {
	info, ok := s.clusters.LookupKind(clusterID, kind)
	if !ok {
		return nil, "", fmt.Errorf("unknown resource type %q", kind)
	}
	if !info.Namespaced {
		opts.Namespace = domain.AllNamespaces
	}
	if opts.Limit <= 0 || opts.Limit > 100 {
		opts.Limit = 100
	}

	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return nil, "", err
	}
	gvr := kube.GVRFor(info.Group, info.Version, info.Resource)

	listOpts := metav1.ListOptions{Limit: opts.Limit, Continue: opts.Continue}
	var list *unstructured.UnstructuredList
	if info.Namespaced && opts.Namespace != domain.AllNamespaces {
		list, err = client.Dynamic.Resource(gvr).Namespace(opts.Namespace).List(ctx, listOpts)
	} else {
		list, err = client.Dynamic.Resource(gvr).List(ctx, listOpts)
	}
	if err != nil {
		return nil, "", fmt.Errorf("list %s: %w", info.Resource, err)
	}

	out := make([]*unstructured.Unstructured, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, &list.Items[i])
	}
	return out, list.GetContinue(), nil
}