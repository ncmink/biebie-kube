package export

import (
	"sort"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
)

const (
	maxIngressHosts     = 20
	maxIngressBackends  = 20
	maxEndpointPorts    = 32
	maxEndpointTargets  = 20
	maxEndpointNodeRefs = 20
)

// projectIngress builds a safe Ingress summary.
// TLS Secret names (spec.tls[*].secretName), annotations, snippets, and raw URL
// paths are strictly excluded. Backend Service references require networking.services.
func projectIngress(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) (*IngressSummaryDetails, string) {
	out := &IngressSummaryDetails{}
	if cls, _, _ := unstructured.NestedString(obj.Object, "spec", "ingressClassName"); cls != "" {
		out.IngressClassName = cleanObjectName(cls)
	}

	rules, _, _ := unstructured.NestedSlice(obj.Object, "spec", "rules")
	seenHosts := map[string]bool{}
	for _, rawRule := range rules {
		rm, ok := rawRule.(map[string]any)
		if !ok {
			continue
		}
		host, _, _ := unstructured.NestedString(rm, "host")
		if host == "" {
			continue
		}
		cleaned := cleanHostname(host)
		if seenHosts[cleaned] {
			continue
		}
		seenHosts[cleaned] = true
		if len(out.Hosts) < maxIngressHosts {
			out.Hosts = append(out.Hosts, cleaned)
		} else {
			out.HostsTruncated = true
		}
	}

	tlsList, _, _ := unstructured.NestedSlice(obj.Object, "spec", "tls")
	out.TLSConfigured = len(tlsList) > 0
	seenTLSHosts := map[string]bool{}
	for _, rawTLS := range tlsList {
		tm, ok := rawTLS.(map[string]any)
		if !ok {
			continue
		}
		// NOTE: tm["secretName"] is intentionally never accessed or exported.
		hosts, _, _ := unstructured.NestedStringSlice(tm, "hosts")
		for _, h := range hosts {
			h = strings.ToLower(strings.TrimSpace(h))
			if h != "" {
				seenTLSHosts[h] = true
			}
		}
	}
	out.TLSHostCount = len(seenTLSHosts)

	lbIngress, _, _ := unstructured.NestedSlice(obj.Object, "status", "loadBalancer", "ingress")
	out.LoadBalancerAllocated = len(lbIngress) > 0

	var rawBackends []IngressBackendSummary
	seenBackends := map[string]bool{}
	collectBackend := func(backendMap map[string]any) {
		if len(backendMap) == 0 {
			return
		}
		if resMap := nestedMap(backendMap, "resource"); len(resMap) > 0 {
			rKind, _, _ := unstructured.NestedString(resMap, "kind")
			rName, _, _ := unstructured.NestedString(resMap, "name")
			rGroup, _, _ := unstructured.NestedString(resMap, "apiGroup")
			apiVer := "v1"
			if rGroup != "" {
				apiVer = rGroup + "/v1"
			}
			if _, ok := scope.resolveController(apiVer, rKind, obj.GetNamespace()); !ok && (rKind != "" || rName != "") {
				withheld.add("backendResource")
			}
		}
		svcMap := nestedMap(backendMap, "service")
		if len(svcMap) == 0 {
			return
		}
		svcName, _, _ := unstructured.NestedString(svcMap, "name")
		if svcName == "" {
			return
		}
		portStr := ""
		if pNum, found, err := unstructured.NestedInt64(svcMap, "port", "number"); err == nil && found && pNum > 0 {
			portStr = strconv.FormatInt(pNum, 10)
		} else if pName, _, _ := unstructured.NestedString(svcMap, "port", "name"); pName != "" {
			portStr = cleanObjectName(pName)
		}
		key := svcName + ":" + portStr
		if seenBackends[key] {
			return
		}
		seenBackends[key] = true
		rawBackends = append(rawBackends, IngressBackendSummary{
			ServiceName: cleanRequiredName(svcName),
			Port:        portStr,
		})
	}

	collectBackend(nestedMap(obj.Object, "spec", "defaultBackend"))
	for _, rawRule := range rules {
		rm, ok := rawRule.(map[string]any)
		if !ok {
			continue
		}
		paths, _, _ := unstructured.NestedSlice(rm, "http", "paths")
		for _, rawPath := range paths {
			pm, ok := rawPath.(map[string]any)
			if !ok {
				continue
			}
			collectBackend(nestedMap(pm, "backend"))
		}
	}

	if len(rawBackends) > 0 {
		if scope.allowKind(domain.KindService, obj.GetNamespace()) {
			sort.Slice(rawBackends, func(i, j int) bool {
				if rawBackends[i].ServiceName != rawBackends[j].ServiceName {
					return rawBackends[i].ServiceName < rawBackends[j].ServiceName
				}
				return rawBackends[i].Port < rawBackends[j].Port
			})
			if len(rawBackends) > maxIngressBackends {
				rawBackends = rawBackends[:maxIngressBackends]
			}
			out.BackendServices = rawBackends
		} else {
			withheld.add("backendServices")
		}
	}

	status := "Configured"
	if out.LoadBalancerAllocated {
		status = "Allocated"
	}
	return out, status
}

// projectEndpointSlice builds a safe EndpointSlice summary.
// Individual endpoint addresses (IPs/FQDNs) are never exported; absent or nil
// endpoint readiness is preserved as Unknown rather than coerced to false/healthy.
func projectEndpointSlice(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) *EndpointSliceSummaryDetails {
	addrType, _, _ := unstructured.NestedString(obj.Object, "addressType")
	cleanedAddrType := cleanEnum(addrType)
	if cleanedAddrType == "" {
		cleanedAddrType = "unknown"
	}
	out := &EndpointSliceSummaryDetails{
		AddressType: cleanedAddrType,
	}

	if labels := obj.GetLabels(); labels != nil {
		if svcName := strings.TrimSpace(labels["kubernetes.io/service-name"]); svcName != "" {
			if scope.allowKind(domain.KindService, obj.GetNamespace()) {
				out.ServiceName = cleanRequiredName(svcName)
			} else {
				withheld.add("serviceName")
			}
		}
	}

	endpoints, _, _ := unstructured.NestedSlice(obj.Object, "endpoints")
	seenTargets := map[string]bool{}
	seenNodes := map[string]bool{}
	nodeAllowed := scope.allowKind(domain.KindNode, "")

	for _, rawEP := range endpoints {
		ep, ok := rawEP.(map[string]any)
		if !ok {
			continue
		}
		// NOTE: ep["addresses"] is intentionally never accessed or exported.
		out.EndpointsSummary.Total++

		readyRaw, readyFound, _ := unstructured.NestedFieldNoCopy(ep, "conditions", "ready")
		if !readyFound || readyRaw == nil {
			out.EndpointsSummary.Unknown++
		} else if readyBool, ok := readyRaw.(bool); ok {
			if readyBool {
				out.EndpointsSummary.Ready++
			} else {
				out.EndpointsSummary.NotReady++
			}
		} else {
			out.EndpointsSummary.Unknown++
		}

		if serving, found, err := unstructured.NestedBool(ep, "conditions", "serving"); err == nil && found && serving {
			out.EndpointsSummary.Serving++
		}
		if term, found, err := unstructured.NestedBool(ep, "conditions", "terminating"); err == nil && found && term {
			out.EndpointsSummary.Terminating++
		}

		if nodeName, _, _ := unstructured.NestedString(ep, "nodeName"); nodeName != "" {
			if nodeAllowed {
				cleaned := cleanRequiredName(nodeName)
				seenNodes[cleaned] = true
			} else {
				withheld.add("nodeName")
			}
		}

		if refMap := nestedMap(ep, "targetRef"); len(refMap) > 0 {
			rKind, _, _ := unstructured.NestedString(refMap, "kind")
			rName, _, _ := unstructured.NestedString(refMap, "name")
			rNS, _, _ := unstructured.NestedString(refMap, "namespace")
			rVer, _, _ := unstructured.NestedString(refMap, "apiVersion")
			if rKind != "" || rName != "" {
				targetNS := rNS
				if targetNS == "" {
					targetNS = obj.GetNamespace()
				}
				if resolved, ok := scope.resolveObject(rVer, rKind, targetNS); ok && rName != "" {
					key := string(resolved.Kind) + "/" + targetNS + "/" + rName
					if !seenTargets[key] {
						seenTargets[key] = true
						if len(out.TargetRefs) < maxEndpointTargets {
							out.TargetRefs = append(out.TargetRefs, ResourceLink{
								Kind:      string(resolved.Kind),
								APIGroup:  resolved.APIGroup,
								Namespace: cleanObjectName(targetNS),
								Name:      cleanRequiredName(rName),
							})
						} else {
							out.TargetsTruncated = true
						}
					}
				} else {
					withheld.add("targetRef")
				}
			}
		}
	}

	if len(seenNodes) > 0 {
		nodes := make([]string, 0, len(seenNodes))
		for n := range seenNodes {
			nodes = append(nodes, n)
		}
		sort.Strings(nodes)
		if len(nodes) > maxEndpointNodeRefs {
			nodes = nodes[:maxEndpointNodeRefs]
		}
		out.NodeNames = nodes
	}

	ports, _, _ := unstructured.NestedSlice(obj.Object, "ports")
	for i, rawPort := range ports {
		if i >= maxEndpointPorts {
			break
		}
		pm, ok := rawPort.(map[string]any)
		if !ok {
			continue
		}
		ps := EndpointPortSummary{}
		if name, _, _ := unstructured.NestedString(pm, "name"); name != "" {
			ps.Name = cleanObjectName(name)
		}
		if portNum, found, err := unstructured.NestedInt64(pm, "port"); err == nil && found {
			v := clampInt32(portNum)
			ps.Port = &v
		}
		if proto, _, _ := unstructured.NestedString(pm, "protocol"); proto != "" {
			ps.Protocol = cleanEnum(proto)
		}
		if appProto, _, _ := unstructured.NestedString(pm, "appProtocol"); appProto != "" {
			ps.AppProtocol = cleanEnum(appProto)
		}
		out.Ports = append(out.Ports, ps)
	}

	return out
}

// projectNetworkPolicy exports policy types and bounded rule/selector counts only.
// Raw CIDR blocks, selector label keys/values, and peer namespace names are
// omitted, and actual CNI policy enforcement or connectivity is never inferred.
func projectNetworkPolicy(obj *unstructured.Unstructured) *NetworkPolicySummaryDetails {
	out := &NetworkPolicySummaryDetails{}

	rawTypes, _, _ := unstructured.NestedStringSlice(obj.Object, "spec", "policyTypes")
	for _, t := range rawTypes {
		switch t {
		case "Ingress", "Egress":
			out.PolicyTypes = append(out.PolicyTypes, t)
		}
	}

	matchLabels, _, _ := unstructured.NestedMap(obj.Object, "spec", "podSelector", "matchLabels")
	matchExprs, _, _ := unstructured.NestedSlice(obj.Object, "spec", "podSelector", "matchExpressions")
	out.PodSelector = SelectorSummary{
		MatchesAll:           len(matchLabels) == 0 && len(matchExprs) == 0,
		MatchLabelCount:      len(matchLabels),
		MatchExpressionCount: len(matchExprs),
	}

	ingressRules, _, _ := unstructured.NestedSlice(obj.Object, "spec", "ingress")
	egressRules, _, _ := unstructured.NestedSlice(obj.Object, "spec", "egress")
	out.IngressRuleCount = len(ingressRules)
	out.EgressRuleCount = len(egressRules)

	if len(ingressRules) > 0 {
		out.IngressPeerSummary = summarizeNetPolRules(ingressRules, "from")
	}
	if len(egressRules) > 0 {
		out.EgressPeerSummary = summarizeNetPolRules(egressRules, "to")
	}
	return out
}

func summarizeNetPolRules(rules []any, peerKey string) *NetworkPolicyPeerSummary {
	sum := &NetworkPolicyPeerSummary{}
	for _, rawRule := range rules {
		rm, ok := rawRule.(map[string]any)
		if !ok {
			continue
		}
		ports, _, _ := unstructured.NestedSlice(rm, "ports")
		sum.PortCount += len(ports)

		peers, _, _ := unstructured.NestedSlice(rm, peerKey)
		for _, rawPeer := range peers {
			pm, ok := rawPeer.(map[string]any)
			if !ok {
				continue
			}
			if _, hasPod := pm["podSelector"]; hasPod {
				sum.PodSelectorCount++
			}
			if _, hasNS := pm["namespaceSelector"]; hasNS {
				sum.NamespaceSelectorCount++
			}
			if _, hasIP := pm["ipBlock"]; hasIP {
				sum.IPBlockCount++
			}
		}
	}
	return sum
}
