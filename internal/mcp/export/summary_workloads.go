package export

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
	"biebie-kube/internal/resources"
)

const (
	maxPodContainers = 32
	maxPodVolumes    = 32
	maxWorkloadImgs  = 16
	maxServicePorts  = 32
	maxNodeRoles     = 16
)

var (
	allowedPodConditionTypes = map[string]bool{
		"PodScheduled":     true,
		"Initialized":      true,
		"ContainersReady":  true,
		"Ready":            true,
		"DisruptionTarget": true,
	}
	allowedDeployConditionTypes = map[string]bool{
		"Available":      true,
		"Progressing":    true,
		"ReplicaFailure": true,
	}
	allowedNodeConditionTypes = map[string]bool{
		"Ready":              true,
		"MemoryPressure":     true,
		"DiskPressure":       true,
		"PIDPressure":        true,
		"NetworkUnavailable": true,
	}
)

func extractControllerRef(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) *ResourceLink {
	refs, _, _ := unstructured.NestedSlice(obj.Object, "metadata", "ownerReferences")
	for _, raw := range refs {
		rm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		isCtrl, _, _ := unstructured.NestedBool(rm, "controller")
		if !isCtrl {
			continue
		}
		apiVer, _, _ := unstructured.NestedString(rm, "apiVersion")
		kindName, _, _ := unstructured.NestedString(rm, "kind")
		name, _, _ := unstructured.NestedString(rm, "name")
		if kindName == "" && name == "" {
			continue
		}
		if resolved, ok := scope.resolveController(apiVer, kindName, obj.GetNamespace()); ok && name != "" {
			return &ResourceLink{
				Kind:     string(resolved.Kind),
				APIGroup: resolved.APIGroup,
				Name:     cleanRequiredName(name),
			}
		}
		withheld.add("controlledBy")
		return nil
	}
	return nil
}

func projectPod(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) ([]ContainerSummary, *PodSummaryDetails) {
	phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
	qos, _, _ := unstructured.NestedString(obj.Object, "status", "qosClass")
	details := &PodSummaryDetails{
		Phase:        cleanEnum(phase),
		QOSClass:     cleanEnum(qos),
		ControlledBy: extractControllerRef(obj, scope, withheld),
		Conditions:   extractSafeConditions(obj.Object, allowedPodConditionTypes),
	}

	if nodeName, _, _ := unstructured.NestedString(obj.Object, "spec", "nodeName"); nodeName != "" {
		if scope.allowKind(domain.KindNode, "") {
			details.NodeName = cleanRequiredName(nodeName)
		} else {
			withheld.add("nodeName")
		}
	}

	rawVols, _, _ := unstructured.NestedSlice(obj.Object, "spec", "volumes")
	for i, rawVol := range rawVols {
		if i >= maxPodVolumes {
			break
		}
		vm, ok := rawVol.(map[string]any)
		if !ok {
			continue
		}
		vName, _, _ := unstructured.NestedString(vm, "name")
		if vName == "" {
			continue
		}
		// Only the volume's own mount identifier and structural type enum are
		// exported; referenced secretName/configMap/claimName/hostPath.path are never read.
		details.Volumes = append(details.Volumes, PodVolumeSummary{
			Name: cleanRequiredName(vName),
			Type: classifyUnstructuredVolume(vm),
		})
	}

	containers := buildPodContainerSummaries(obj)
	return containers, details
}

func classifyUnstructuredVolume(vm map[string]any) string {
	for _, pair := range []struct {
		key, label string
	}{
		{"secret", "secret"},
		{"configMap", "configMap"},
		{"persistentVolumeClaim", "persistentVolumeClaim"},
		{"emptyDir", "emptyDir"},
		{"projected", "projected"},
		{"downwardAPI", "downwardAPI"},
		{"csi", "csi"},
		{"ephemeral", "ephemeral"},
		{"hostPath", "hostPath"},
	} {
		if _, ok := vm[pair.key]; ok {
			return pair.label
		}
	}
	return "other"
}

func buildPodContainerSummaries(obj *unstructured.Unstructured) []ContainerSummary {
	statusByName := map[string]map[string]any{}
	initStatusByName := map[string]map[string]any{}

	initStatuses, _, _ := unstructured.NestedSlice(obj.Object, "status", "initContainerStatuses")
	for _, raw := range initStatuses {
		if sm, ok := raw.(map[string]any); ok {
			if n, _, _ := unstructured.NestedString(sm, "name"); n != "" {
				initStatusByName[n] = sm
			}
		}
	}
	regStatuses, _, _ := unstructured.NestedSlice(obj.Object, "status", "containerStatuses")
	for _, raw := range regStatuses {
		if sm, ok := raw.(map[string]any); ok {
			if n, _, _ := unstructured.NestedString(sm, "name"); n != "" {
				statusByName[n] = sm
			}
		}
	}

	var out []ContainerSummary
	seenInit := map[string]bool{}
	initSpecs, _, _ := unstructured.NestedSlice(obj.Object, "spec", "initContainers")
	for _, raw := range initSpecs {
		if len(out) >= maxPodContainers {
			return out
		}
		specMap, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(specMap, "name")
		seenInit[name] = true
		out = append(out, summarizeOneContainer(specMap, initStatusByName[name], true))
	}
	for _, raw := range initStatuses {
		if len(out) >= maxPodContainers {
			return out
		}
		sm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(sm, "name")
		if seenInit[name] {
			continue
		}
		out = append(out, summarizeOneContainer(nil, sm, true))
	}

	seenReg := map[string]bool{}
	regSpecs, _, _ := unstructured.NestedSlice(obj.Object, "spec", "containers")
	for _, raw := range regSpecs {
		if len(out) >= maxPodContainers {
			return out
		}
		specMap, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(specMap, "name")
		seenReg[name] = true
		out = append(out, summarizeOneContainer(specMap, statusByName[name], false))
	}
	for _, raw := range regStatuses {
		if len(out) >= maxPodContainers {
			return out
		}
		sm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(sm, "name")
		if seenReg[name] {
			continue
		}
		out = append(out, summarizeOneContainer(nil, sm, false))
	}
	return out
}

func summarizeOneContainer(specMap, statusMap map[string]any, isInit bool) ContainerSummary {
	rawName := ""
	rawImg := ""
	if specMap != nil {
		rawName, _, _ = unstructured.NestedString(specMap, "name")
		rawImg, _, _ = unstructured.NestedString(specMap, "image")
	}
	if statusMap != nil {
		if rawName == "" {
			rawName, _, _ = unstructured.NestedString(statusMap, "name")
		}
		if rawImg == "" {
			rawImg, _, _ = unstructured.NestedString(statusMap, "image")
		}
	}
	name := rawName
	if !nameValue.MatchString(name) {
		name = RedactedValue
	}

	cs := ContainerSummary{
		Name:     name,
		Image:    cleanImage(rawImg),
		Init:     isInit,
		State:    "unknown",
		Requests: extractResourceQuantities(nestedMap(specMap, "resources", "requests")),
		Limits:   extractResourceQuantities(nestedMap(specMap, "resources", "limits")),
	}
	if statusMap == nil {
		return cs
	}

	cs.Ready, _, _ = unstructured.NestedBool(statusMap, "ready")
	cs.Restarts, _, _ = unstructured.NestedInt64(statusMap, "restartCount")
	state, reason := containerState(statusMap)
	cs.State = state
	cs.Reason = ContainerReason(reason)
	if state == "terminated" {
		if cs.Reason == "" {
			cs.Reason = "unknown"
		}
		cs.ExitCode, cs.FinishedAt = terminationDetail(nestedMap(statusMap, "state", "terminated"))
	}

	if termMap, found, _ := unstructured.NestedMap(statusMap, "lastState", "terminated"); found && len(termMap) > 0 {
		lastReason, _, _ := unstructured.NestedString(termMap, "reason")
		cs.LastTerminationReason = ContainerReason(lastReason)
		if cs.LastTerminationReason == "" {
			cs.LastTerminationReason = "unknown"
		}
		cs.LastExitCode, cs.LastFinishedAt = terminationDetail(termMap)
	}
	return cs
}

// terminationDetail reads the exit code and finish time of one terminated
// state. The message is deliberately not read.
func terminationDetail(term map[string]any) (*int32, *time.Time) {
	var code *int32
	if exitCode, found, err := unstructured.NestedInt64(term, "exitCode"); err == nil && found {
		c := clampInt32(exitCode)
		code = &c
	}
	var finished *time.Time
	if raw, found, _ := unstructured.NestedString(term, "finishedAt"); found {
		if ts, err := time.Parse(time.RFC3339, raw); err == nil {
			utc := ts.UTC()
			finished = &utc
		}
	}
	return code, finished
}

func extractResourceQuantities(resMap map[string]any) *ResourceQuantities {
	if len(resMap) == 0 {
		return nil
	}
	out := &ResourceQuantities{}
	hasAny := false
	if cpu, _, _ := unstructured.NestedString(resMap, "cpu"); cpu != "" {
		out.CPU = cleanQuantity(cpu)
		hasAny = true
	}
	if mem, _, _ := unstructured.NestedString(resMap, "memory"); mem != "" {
		out.Memory = cleanQuantity(mem)
		hasAny = true
	}
	if pods, _, _ := unstructured.NestedString(resMap, "pods"); pods != "" {
		out.Pods = cleanQuantity(pods)
		hasAny = true
	}
	for k, rawV := range resMap {
		if !resources.IsGPUResourceName(k) {
			continue
		}
		s := fmt.Sprint(rawV)
		qty, err := resource.ParseQuantity(s)
		if err != nil {
			continue
		}
		if out.GPU == nil {
			out.GPU = make(map[string]int64)
		}
		out.GPU[k] = qty.Value()
		hasAny = true
	}
	if !hasAny {
		return nil
	}
	return out
}

func extractTemplateImages(obj *unstructured.Unstructured, fields ...string) []string {
	containers, _, _ := unstructured.NestedSlice(obj.Object, fields...)
	if len(containers) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, raw := range containers {
		if len(out) >= maxWorkloadImgs {
			break
		}
		cm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		img, _, _ := unstructured.NestedString(cm, "image")
		if img == "" {
			continue
		}
		cleaned := cleanImage(img)
		if seen[cleaned] {
			continue
		}
		seen[cleaned] = true
		out = append(out, cleaned)
	}
	return out
}

func desiredReplicasDefaultOne(obj *unstructured.Unstructured) int32 {
	if v, found, err := unstructured.NestedInt64(obj.Object, "spec", "replicas"); err == nil && found {
		return clampInt32(v)
	}
	return 1
}

func projectDeployment(obj *unstructured.Unstructured) (*Replica, *WorkloadSummaryDetails) {
	rep := &Replica{
		Desired:     desiredReplicasDefaultOne(obj),
		Ready:       clampInt32(nestedInt64(obj.Object, "status", "readyReplicas")),
		Updated:     clampInt32(nestedInt64(obj.Object, "status", "updatedReplicas")),
		Available:   clampInt32(nestedInt64(obj.Object, "status", "availableReplicas")),
		Unavailable: clampInt32(nestedInt64(obj.Object, "status", "unavailableReplicas")),
	}
	strat, _, _ := unstructured.NestedString(obj.Object, "spec", "strategy", "type")
	paused, _, _ := unstructured.NestedBool(obj.Object, "spec", "paused")
	wl := &WorkloadSummaryDetails{
		Strategy:   cleanEnum(strat),
		Paused:     paused,
		Images:     extractTemplateImages(obj, "spec", "template", "spec", "containers"),
		Conditions: extractSafeConditions(obj.Object, allowedDeployConditionTypes),
	}
	return rep, wl
}

func projectStatefulSet(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) (*Replica, *WorkloadSummaryDetails) {
	rep := &Replica{
		Desired:   desiredReplicasDefaultOne(obj),
		Ready:     clampInt32(nestedInt64(obj.Object, "status", "readyReplicas")),
		Current:   clampInt32(nestedInt64(obj.Object, "status", "currentReplicas")),
		Updated:   clampInt32(nestedInt64(obj.Object, "status", "updatedReplicas")),
		Available: clampInt32(nestedInt64(obj.Object, "status", "availableReplicas")),
	}
	strat, _, _ := unstructured.NestedString(obj.Object, "spec", "updateStrategy", "type")
	pmp, _, _ := unstructured.NestedString(obj.Object, "spec", "podManagementPolicy")
	wl := &WorkloadSummaryDetails{
		Strategy:            cleanEnum(strat),
		PodManagementPolicy: cleanEnum(pmp),
		Images:              extractTemplateImages(obj, "spec", "template", "spec", "containers"),
	}
	if svcName, _, _ := unstructured.NestedString(obj.Object, "spec", "serviceName"); svcName != "" {
		if scope.allowKind(domain.KindService, obj.GetNamespace()) {
			wl.ServiceName = cleanRequiredName(svcName)
		} else {
			withheld.add("serviceName")
		}
	}
	return rep, wl
}

func projectDaemonSet(obj *unstructured.Unstructured) (*Replica, *WorkloadSummaryDetails) {
	desired := clampInt32(nestedInt64(obj.Object, "status", "desiredNumberScheduled"))
	current := clampInt32(nestedInt64(obj.Object, "status", "currentNumberScheduled"))
	ready := clampInt32(nestedInt64(obj.Object, "status", "numberReady"))
	updated := clampInt32(nestedInt64(obj.Object, "status", "updatedNumberScheduled"))
	available := clampInt32(nestedInt64(obj.Object, "status", "numberAvailable"))
	unavailable := clampInt32(nestedInt64(obj.Object, "status", "numberUnavailable"))
	misscheduled := clampInt32(nestedInt64(obj.Object, "status", "numberMisscheduled"))

	rep := &Replica{
		Desired:     desired,
		Ready:       ready,
		Current:     current,
		Updated:     updated,
		Available:   available,
		Unavailable: unavailable,
	}
	strat, _, _ := unstructured.NestedString(obj.Object, "spec", "updateStrategy", "type")
	wl := &WorkloadSummaryDetails{
		Strategy: cleanEnum(strat),
		Images:   extractTemplateImages(obj, "spec", "template", "spec", "containers"),
		Scheduled: &DaemonSetScheduled{
			Desired:      desired,
			Current:      current,
			Ready:        ready,
			Updated:      updated,
			Available:    available,
			Misscheduled: misscheduled,
		},
	}
	return rep, wl
}

func projectReplicaSet(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) (*Replica, *WorkloadSummaryDetails) {
	desired := int32(0)
	if v, found, err := unstructured.NestedInt64(obj.Object, "spec", "replicas"); err == nil && found {
		desired = clampInt32(v)
	}
	rep := &Replica{
		Desired:   desired,
		Ready:     clampInt32(nestedInt64(obj.Object, "status", "readyReplicas")),
		Current:   clampInt32(nestedInt64(obj.Object, "status", "replicas")),
		Available: clampInt32(nestedInt64(obj.Object, "status", "availableReplicas")),
	}
	wl := &WorkloadSummaryDetails{
		ControlledBy: extractControllerRef(obj, scope, withheld),
		Images:       extractTemplateImages(obj, "spec", "template", "spec", "containers"),
	}
	if anns := obj.GetAnnotations(); anns != nil {
		if rawRev := strings.TrimSpace(anns["deployment.kubernetes.io/revision"]); rawRev != "" {
			if rev, err := strconv.ParseInt(rawRev, 10, 64); err == nil && rev >= 0 {
				wl.Revision = &rev
			}
		}
	}
	return rep, wl
}

func projectJob(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) *WorkloadSummaryDetails {
	desired := clampInt32(nestedInt64(obj.Object, "spec", "completions"))
	if desired == 0 {
		desired = 1
	}
	wl := &WorkloadSummaryDetails{
		ControlledBy: extractControllerRef(obj, scope, withheld),
		Images:       extractTemplateImages(obj, "spec", "template", "spec", "containers"),
		Completions: &JobCompletions{
			Desired:   desired,
			Succeeded: clampInt32(nestedInt64(obj.Object, "status", "succeeded")),
			Failed:    clampInt32(nestedInt64(obj.Object, "status", "failed")),
			Active:    clampInt32(nestedInt64(obj.Object, "status", "active")),
		},
	}
	if susp, found, err := unstructured.NestedBool(obj.Object, "spec", "suspend"); err == nil && found {
		wl.Suspend = &susp
	}
	rawStart, _, _ := unstructured.NestedString(obj.Object, "status", "startTime")
	rawComp, _, _ := unstructured.NestedString(obj.Object, "status", "completionTime")
	wl.StartTime = parseRFC3339Ptr(rawStart)
	wl.CompletionTime = parseRFC3339Ptr(rawComp)
	if wl.StartTime != nil && wl.CompletionTime != nil {
		dur := int64(wl.CompletionTime.Sub(*wl.StartTime).Seconds())
		if dur < 0 {
			dur = 0
		}
		wl.DurationSec = &dur
	} else if wl.StartTime != nil {
		dur := int64(time.Since(*wl.StartTime).Seconds())
		if dur >= 0 {
			wl.DurationSec = &dur
		}
	}
	return wl
}

func projectCronJob(obj *unstructured.Unstructured) *WorkloadSummaryDetails {
	sched, _, _ := unstructured.NestedString(obj.Object, "spec", "schedule")
	conc, _, _ := unstructured.NestedString(obj.Object, "spec", "concurrencyPolicy")
	activeSlice, _, _ := unstructured.NestedSlice(obj.Object, "status", "active")
	activeCount := len(activeSlice)
	rawLastSched, _, _ := unstructured.NestedString(obj.Object, "status", "lastScheduleTime")
	rawLastSucc, _, _ := unstructured.NestedString(obj.Object, "status", "lastSuccessfulTime")

	wl := &WorkloadSummaryDetails{
		Schedule:           cleanSchedule(sched),
		ConcurrencyPolicy:  cleanEnum(conc),
		ActiveJobsCount:    &activeCount,
		LastScheduleTime:   parseRFC3339Ptr(rawLastSched),
		LastSuccessfulTime: parseRFC3339Ptr(rawLastSucc),
		Images:             extractTemplateImages(obj, "spec", "jobTemplate", "spec", "template", "spec", "containers"),
	}
	if susp, found, err := unstructured.NestedBool(obj.Object, "spec", "suspend"); err == nil && found {
		wl.Suspend = &susp
	}
	return wl
}

func projectService(obj *unstructured.Unstructured) *ServiceSummaryDetails {
	svcType, _, _ := unstructured.NestedString(obj.Object, "spec", "type")
	if svcType == "" {
		svcType = "ClusterIP"
	}
	selector, _, _ := unstructured.NestedMap(obj.Object, "spec", "selector")
	lbIngress, _, _ := unstructured.NestedSlice(obj.Object, "status", "loadBalancer", "ingress")
	affinity, _, _ := unstructured.NestedString(obj.Object, "spec", "sessionAffinity")

	out := &ServiceSummaryDetails{
		ServiceType:              cleanEnum(svcType),
		HasSelector:              len(selector) > 0,
		SelectorCount:            len(selector),
		LoadBalancerIngressCount: len(lbIngress),
		SessionAffinity:          cleanEnum(affinity),
	}

	ports, _, _ := unstructured.NestedSlice(obj.Object, "spec", "ports")
	for i, rawPort := range ports {
		if i >= maxServicePorts {
			break
		}
		pm, ok := rawPort.(map[string]any)
		if !ok {
			continue
		}
		proto, _, _ := unstructured.NestedString(pm, "protocol")
		if proto == "" {
			proto = "TCP"
		}
		ps := ServicePortSummary{
			Port:     clampInt32(nestedInt64(pm, "port")),
			Protocol: cleanEnum(proto),
			NodePort: clampInt32(nestedInt64(pm, "nodePort")),
		}
		if name, _, _ := unstructured.NestedString(pm, "name"); name != "" {
			ps.Name = cleanObjectName(name)
		}
		if appProto, _, _ := unstructured.NestedString(pm, "appProtocol"); appProto != "" {
			ps.AppProtocol = cleanEnum(appProto)
		}
		if rawTarget, found, _ := unstructured.NestedFieldNoCopy(pm, "targetPort"); found && rawTarget != nil {
			switch tv := rawTarget.(type) {
			case int64:
				ps.TargetPort = strconv.FormatInt(tv, 10)
			case int32:
				ps.TargetPort = strconv.FormatInt(int64(tv), 10)
			case int:
				ps.TargetPort = strconv.Itoa(tv)
			case float64:
				ps.TargetPort = strconv.FormatInt(int64(tv), 10)
			case string:
				ps.TargetPort = cleanObjectName(tv)
			}
		}
		out.Ports = append(out.Ports, ps)
	}
	return out
}

func projectNode(obj *unstructured.Unstructured) *NodeSummaryDetails {
	readyState := "unknown"
	rawConds, _, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
	for _, raw := range rawConds {
		cm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		cType, _, _ := unstructured.NestedString(cm, "type")
		if cType != "Ready" {
			continue
		}
		cStatus, _, _ := unstructured.NestedString(cm, "status")
		switch cStatus {
		case "True":
			readyState = "true"
		case "False":
			readyState = "false"
		default:
			readyState = "unknown"
		}
	}

	cordoned, _, _ := unstructured.NestedBool(obj.Object, "spec", "unschedulable")
	var roles []string
	for label := range obj.GetLabels() {
		if role, found := strings.CutPrefix(label, "node-role.kubernetes.io/"); found && role != "" {
			roles = append(roles, cleanEnum(role))
		}
	}
	sort.Strings(roles)
	if len(roles) > maxNodeRoles {
		roles = roles[:maxNodeRoles]
	}

	kubeletVer, _, _ := unstructured.NestedString(obj.Object, "status", "nodeInfo", "kubeletVersion")
	arch, _, _ := unstructured.NestedString(obj.Object, "status", "nodeInfo", "architecture")
	osName, _, _ := unstructured.NestedString(obj.Object, "status", "nodeInfo", "operatingSystem")
	runtimeVer, _, _ := unstructured.NestedString(obj.Object, "status", "nodeInfo", "containerRuntimeVersion")
	taints, _, _ := unstructured.NestedSlice(obj.Object, "spec", "taints")

	return &NodeSummaryDetails{
		ReadyState:              readyState,
		Cordoned:                cordoned,
		Roles:                   roles,
		KubeletVersion:          cleanVersion(kubeletVer),
		Architecture:            cleanEnum(arch),
		OperatingSystem:         cleanEnum(osName),
		ContainerRuntimeVersion: cleanVersion(runtimeVer),
		Allocatable:             extractResourceQuantities(nestedMap(obj.Object, "status", "allocatable")),
		Conditions:              extractSafeConditions(obj.Object, allowedNodeConditionTypes),
		TaintCount:              len(taints),
	}
}
