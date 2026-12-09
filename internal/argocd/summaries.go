package argocd

import (
	"context"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
)

// ApplicationSummary is a safe Argo CD Application row for MCP export.
type ApplicationSummary struct {
	App                  domain.ArgoApp
	DestinationNamespace string
	InClusterDestination bool
}

// ApplicationSummaries lists Applications with destination scope metadata.
// It performs no Secret counting and does not call the Argo CD API.
func (s *Service) ApplicationSummaries(ctx context.Context, clusterID string) ([]ApplicationSummary, error) {
	client, err := s.clusters.Client(clusterID)
	if err != nil {
		return nil, err
	}
	objects, err := listAll(ctx, client, applicationGVR)
	if err != nil {
		return nil, fmt.Errorf("list Argo CD applications: %w", err)
	}
	out := make([]ApplicationSummary, 0, len(objects))
	for _, obj := range objects {
		app := describeApp(obj)
		row := ApplicationSummary{
			App:                  app,
			DestinationNamespace: destinationNamespace(obj),
			InClusterDestination: inClusterDestination(obj),
		}
		out = append(out, row)
	}
	return out, nil
}

func inClusterDestination(app *unstructured.Unstructured) bool {
	server, _, _ := unstructured.NestedString(app.Object, "spec", "destination", "server")
	server = strings.TrimSpace(server)
	if server == "" {
		return true
	}
	lower := strings.ToLower(server)
	return strings.Contains(lower, "kubernetes.default.svc") ||
		strings.Contains(lower, "https://kubernetes.default.svc")
}