package authz

import (
	"errors"
	"sort"
	"strings"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/mcp/permissions"
)

// ResourceIdentity is a listable resource resolved through the approved
// catalogue: the permission that governs it and the exact (apiGroup, version,
// resource) the cluster must serve for that permission to apply.
type ResourceIdentity struct {
	Permission domain.McpResourcePermissionID
	Kind       domain.Kind
	APIGroup   string
	Version    string
	Resource   string
	Namespaced bool
}

var (
	ErrUnsupportedResource    = errors.New("resource type is not available through MCP")
	ErrAmbiguousResource      = errors.New("resource alias is ambiguous; use resource.group")
	ErrAPIIdentityMismatch    = errors.New("cluster does not serve the approved API for this resource")
	ErrUnsupportedAPIVersion  = errors.New("cluster serves an unsupported API version for this resource")
)

var allListableKinds = []domain.Kind{
	domain.KindPod,
	domain.KindDeployment,
	domain.KindStatefulSet,
	domain.KindDaemonSet,
	domain.KindReplicaSet,
	domain.KindJob,
	domain.KindCronJob,
	domain.KindConfigMap,
	domain.KindHorizontalPodAutoscaler,
	domain.KindPodDisruptionBudget,
	domain.KindService,
	domain.KindIngress,
	domain.KindEndpointSlice,
	domain.KindNetworkPolicy,
	domain.KindPersistentVolumeClaim,
	domain.KindPersistentVolume,
	domain.KindStorageClass,
	domain.KindNode,
	domain.KindNamespace,
	domain.KindEvent,
}

// kindAliases are the singular, Kind and short names accepted for each
// listable permission, in addition to the plural, resource.group and
// group/resource forms derived from the catalogue.
var kindAliases = map[domain.McpResourcePermissionID][]string{
	domain.PermPods:              {"pod", "Pod", "po"},
	domain.PermDeploy:            {"deployment", "Deployment", "deploy"},
	domain.PermSTS:               {"statefulset", "StatefulSet", "sts"},
	domain.PermDS:                {"daemonset", "DaemonSet", "ds"},
	domain.PermRS:                {"replicaset", "ReplicaSet", "rs"},
	domain.PermJobs:              {"job", "Job"},
	domain.PermCronJobs:          {"cronjob", "CronJob", "cj"},
	domain.PermConfigMaps:        {"configmap", "ConfigMap", "cm"},
	domain.PermHPA:               {"horizontalpodautoscaler", "HorizontalPodAutoscaler", "hpa"},
	domain.PermPDB:               {"poddisruptionbudget", "PodDisruptionBudget", "pdb"},
	domain.PermSvc:               {"service", "Service", "svc"},
	domain.PermIngresses:         {"ingress", "Ingress", "ing"},
	domain.PermEndpointSlices:    {"endpointslice", "EndpointSlice"},
	domain.PermNetworkPolicies:   {"networkpolicy", "NetworkPolicy", "netpol"},
	domain.PermPVC:               {"persistentvolumeclaim", "PersistentVolumeClaim", "pvc"},
	domain.PermPersistentVolumes: {"persistentvolume", "PersistentVolume", "pv"},
	domain.PermStorageClasses:    {"storageclass", "StorageClass", "sc"},
	domain.PermNodes:             {"node", "Node", "no"},
	domain.PermNamespaces:        {"namespace", "Namespace", "ns"},
	domain.PermEventsRead:        {"event", "Event", "ev", "events"},
}

type aliasTable struct {
	byAlias   map[string]ResourceIdentity
	ambiguous map[string]struct{}
}

var aliases = buildAliasTable()

func buildAliasTable() aliasTable {
	return buildAliasTableFrom(permissions.ImplementedSet())
}

func buildAliasTableFrom(defs map[domain.McpResourcePermissionID]domain.McpPermissionDefinition) aliasTable {
	t := aliasTable{byAlias: map[string]ResourceIdentity{}, ambiguous: map[string]struct{}{}}
	add := func(alias string, id ResourceIdentity) {
		key := strings.ToLower(alias)
		if prev, ok := t.byAlias[key]; ok && prev != id {
			t.ambiguous[key] = struct{}{}
			return
		}
		t.byAlias[key] = id
	}
	for id, def := range defs {
		if def.EvidenceOnly {
			continue
		}
		kind, ok := kindForPermission(id)
		if !ok {
			continue
		}
		catInfo, _ := domain.Lookup(kind)
		identity := ResourceIdentity{
			Permission: id,
			Kind:       kind,
			APIGroup:   def.APIGroup,
			Version:    catInfo.Version,
			Resource:   def.Resource,
			Namespaced: catInfo.Namespaced,
		}
		add(def.Resource, identity)
		if def.APIGroup != "" {
			add(def.Resource+"."+def.APIGroup, identity)
			add(def.APIGroup+"/"+def.Resource, identity)
		}
		for _, alias := range kindAliases[id] {
			add(alias, identity)
		}
	}
	for key := range t.ambiguous {
		delete(t.byAlias, key)
	}
	return t
}

func kindForPermission(id domain.McpResourcePermissionID) (domain.Kind, bool) {
	for _, kind := range allListableKinds {
		if perm, ok := PermissionForKind(kind); ok && perm == id {
			return kind, true
		}
	}
	return "", false
}

// ApprovedVersion returns the compiled-in Kubernetes API version expected by
// Biebie's safe projection for a permission's resource, or "" when evidence-only.
func ApprovedVersion(id domain.McpResourcePermissionID) string {
	kind, ok := kindForPermission(id)
	if !ok {
		return ""
	}
	info, ok := domain.Lookup(kind)
	if !ok {
		return ""
	}
	return info.Version
}

// NormalizeResource resolves a caller-supplied kind or resource name through
// the approved implemented catalogue only. Unknown, CRD-looking or ambiguous
// names are rejected rather than guessed.
func NormalizeResource(raw string) (ResourceIdentity, error) {
	key := strings.ToLower(raw)
	if key == "" || len(key) > 128 || strings.TrimSpace(key) != key {
		return ResourceIdentity{}, ErrUnsupportedResource
	}
	t := buildAliasTable()
	if _, ok := t.ambiguous[key]; ok {
		return ResourceIdentity{}, ErrAmbiguousResource
	}
	id, ok := t.byAlias[key]
	if !ok {
		return ResourceIdentity{}, ErrUnsupportedResource
	}
	return id, nil
}

// parseAPIVersion splits a Kubernetes apiVersion ("v1" or "group/version")
// strictly without guessing malformed inputs.
func parseAPIVersion(apiVersion string) (group, version string, ok bool) {
	if apiVersion == "" || strings.TrimSpace(apiVersion) != apiVersion || len(apiVersion) > 128 {
		return "", "", false
	}
	if !strings.Contains(apiVersion, "/") {
		return "", apiVersion, true
	}
	parts := strings.Split(apiVersion, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// ResolveCrossVersionRef resolves an OwnerReference or HPA scaleTargetRef where
// apiVersion is mandatory, verifying exact (apiGroup, version, kind) identity.
func ResolveCrossVersionRef(apiVersion, kindName string) (ResourceIdentity, error) {
	group, version, ok := parseAPIVersion(apiVersion)
	if !ok {
		return ResourceIdentity{}, ErrUnsupportedResource
	}
	id, err := NormalizeResource(kindName)
	if err != nil {
		return ResourceIdentity{}, err
	}
	if id.APIGroup != group {
		return ResourceIdentity{}, ErrAPIIdentityMismatch
	}
	if id.Version != "" && id.Version != version {
		return ResourceIdentity{}, ErrUnsupportedAPIVersion
	}
	return id, nil
}

// ResolveObjectRef resolves a corev1.ObjectReference (such as EndpointSlice
// targetRef or PV claimRef), where Kubernetes controllers may omit apiVersion
// for core v1 objects. Non-empty apiVersion still requires exact group/version.
func ResolveObjectRef(apiVersion, kindName string) (ResourceIdentity, error) {
	if apiVersion == "" {
		id, err := NormalizeResource(kindName)
		if err != nil {
			return ResourceIdentity{}, err
		}
		if id.APIGroup != "" {
			return ResourceIdentity{}, ErrAPIIdentityMismatch
		}
		return id, nil
	}
	return ResolveCrossVersionRef(apiVersion, kindName)
}

// AliasesFor returns the canonical kind and sorted accepted aliases for a
// listable permission. Evidence-only permissions have none.
func AliasesFor(id domain.McpResourcePermissionID) (domain.Kind, []string) {
	t := buildAliasTable()
	var kind domain.Kind
	var out []string
	for alias, identity := range t.byAlias {
		if identity.Permission == id {
			kind = identity.Kind
			out = append(out, alias)
		}
	}
	sort.Strings(out)
	return kind, out
}

// KindLookup resolves a kind against the cluster's discovered catalogue.
type KindLookup func(domain.Kind) (domain.KindInfo, bool)

// VerifyServedIdentity confirms the cluster maps the kind to exactly the
// approved (apiGroup, version, resource), so a shadowing CRD or an unsupported
// beta/legacy API version can never be authorized or misprojected.
func VerifyServedIdentity(id ResourceIdentity, lookup KindLookup) error {
	if lookup == nil {
		return ErrAPIIdentityMismatch
	}
	info, ok := lookup(id.Kind)
	if !ok || info.Group != id.APIGroup || info.Resource != id.Resource || info.Namespaced != id.Namespaced {
		return ErrAPIIdentityMismatch
	}
	if id.Version != "" && info.Version != id.Version {
		return ErrUnsupportedAPIVersion
	}
	return nil
}
