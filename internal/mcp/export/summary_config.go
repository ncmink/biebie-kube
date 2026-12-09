package export

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const maxHPAMetrics = 16

var allowedHPAConditionTypes = map[string]bool{
	"AbleToScale":    true,
	"ScalingActive":  true,
	"ScalingLimited": true,
}

func projectHPA(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) *HPASummaryDetails {
	out := &HPASummaryDetails{
		MaxReplicas:     clampInt32(nestedInt64(obj.Object, "spec", "maxReplicas")),
		CurrentReplicas: clampInt32(nestedInt64(obj.Object, "status", "currentReplicas")),
		DesiredReplicas: clampInt32(nestedInt64(obj.Object, "status", "desiredReplicas")),
	}
	if minRep, found, err := unstructured.NestedInt64(obj.Object, "spec", "minReplicas"); err == nil && found {
		v := clampInt32(minRep)
		out.MinReplicas = &v
	}

	targetKind, _, _ := unstructured.NestedString(obj.Object, "spec", "scaleTargetRef", "kind")
	targetName, _, _ := unstructured.NestedString(obj.Object, "spec", "scaleTargetRef", "name")
	targetAPIVer, _, _ := unstructured.NestedString(obj.Object, "spec", "scaleTargetRef", "apiVersion")
	if targetKind != "" || targetName != "" {
		if resolved, ok := scope.resolveController(targetAPIVer, targetKind, obj.GetNamespace()); ok && targetName != "" {
			out.ScaleTargetRef = &ResourceLink{
				Kind:     string(resolved.Kind),
				APIGroup: resolved.APIGroup,
				Name:     cleanRequiredName(targetName),
			}
		} else {
			withheld.add("scaleTargetRef")
		}
	}

	specMetrics, _, _ := unstructured.NestedSlice(obj.Object, "spec", "metrics")
	curMetrics, _, _ := unstructured.NestedSlice(obj.Object, "status", "currentMetrics")
	for i, raw := range specMetrics {
		if i >= maxHPAMetrics {
			break
		}
		specMap, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		var curMap map[string]any
		if i < len(curMetrics) {
			curMap, _ = curMetrics[i].(map[string]any)
		}
		if m, keep := projectHPAMetric(specMap, curMap, obj.GetNamespace(), scope, withheld); keep {
			out.MetricsSummary = append(out.MetricsSummary, m)
		}
	}

	out.Conditions = extractSafeConditions(obj.Object, allowedHPAConditionTypes)
	return out
}

func projectHPAMetric(
	specMap, curMap map[string]any,
	namespace string,
	scope ProjectionScope,
	withheld *withheldSet,
) (HPAMetricSummary, bool) {
	mType, _, _ := unstructured.NestedString(specMap, "type")
	switch mType {
	case "Resource":
		resName, _, _ := unstructured.NestedString(specMap, "resource", "name")
		out := HPAMetricSummary{
			Type: "Resource",
			Name: cleanEnum(resName),
		}
		populateHPATarget(&out, nestedMap(specMap, "resource", "target"))
		populateHPACurrent(&out, nestedMap(curMap, "resource", "current"))
		return out, true
	case "ContainerResource":
		resName, _, _ := unstructured.NestedString(specMap, "containerResource", "name")
		container, _, _ := unstructured.NestedString(specMap, "containerResource", "container")
		out := HPAMetricSummary{
			Type:      "ContainerResource",
			Name:      cleanEnum(resName),
			Container: cleanObjectName(container),
		}
		populateHPATarget(&out, nestedMap(specMap, "containerResource", "target"))
		populateHPACurrent(&out, nestedMap(curMap, "containerResource", "current"))
		return out, true
	case "Pods":
		// Metric name only; metric.selector labels are omitted.
		name, _, _ := unstructured.NestedString(specMap, "pods", "metric", "name")
		out := HPAMetricSummary{
			Type: "Pods",
			Name: cleanEnum(name),
		}
		populateHPATarget(&out, nestedMap(specMap, "pods", "target"))
		populateHPACurrent(&out, nestedMap(curMap, "pods", "current"))
		return out, true
	case "External":
		// Metric identifier only; external.metric.selector is strictly omitted
		// so external query strings, tenant IDs, or embedded credentials never leak.
		name, _, _ := unstructured.NestedString(specMap, "external", "metric", "name")
		out := HPAMetricSummary{
			Type: "External",
			Name: cleanEnum(name),
		}
		populateHPATarget(&out, nestedMap(specMap, "external", "target"))
		populateHPACurrent(&out, nestedMap(curMap, "external", "current"))
		return out, true
	case "Object":
		name, _, _ := unstructured.NestedString(specMap, "object", "metric", "name")
		out := HPAMetricSummary{
			Type: "Object",
			Name: cleanEnum(name),
		}
		populateHPATarget(&out, nestedMap(specMap, "object", "target"))
		populateHPACurrent(&out, nestedMap(curMap, "object", "current"))

		descKind, _, _ := unstructured.NestedString(specMap, "object", "describedObject", "kind")
		descName, _, _ := unstructured.NestedString(specMap, "object", "describedObject", "name")
		descVer, _, _ := unstructured.NestedString(specMap, "object", "describedObject", "apiVersion")
		if descKind != "" || descName != "" {
			if resolved, ok := scope.resolveController(descVer, descKind, namespace); ok && descName != "" {
				out.DescribedObject = &ResourceLink{
					Kind:     string(resolved.Kind),
					APIGroup: resolved.APIGroup,
					Name:     cleanRequiredName(descName),
				}
			} else {
				withheld.add("metricsDescribedObject")
			}
		}
		return out, true
	default:
		return HPAMetricSummary{}, false
	}
}

func populateHPATarget(out *HPAMetricSummary, target map[string]any) {
	if len(target) == 0 {
		return
	}
	if tType, _, _ := unstructured.NestedString(target, "type"); tType != "" {
		out.TargetType = cleanEnum(tType)
	}
	if util, found, err := unstructured.NestedInt64(target, "averageUtilization"); err == nil && found {
		v := clampInt32(util)
		out.TargetAverageUtilization = &v
	}
	if avgVal, _, _ := unstructured.NestedString(target, "averageValue"); avgVal != "" {
		out.TargetValue = cleanQuantity(avgVal)
	} else if val, _, _ := unstructured.NestedString(target, "value"); val != "" {
		out.TargetValue = cleanQuantity(val)
	}
}

func populateHPACurrent(out *HPAMetricSummary, current map[string]any) {
	if len(current) == 0 {
		return
	}
	if util, found, err := unstructured.NestedInt64(current, "averageUtilization"); err == nil && found {
		v := clampInt32(util)
		out.CurrentAverageUtilization = &v
	}
	if avgVal, _, _ := unstructured.NestedString(current, "averageValue"); avgVal != "" {
		out.CurrentValue = cleanQuantity(avgVal)
	} else if val, _, _ := unstructured.NestedString(current, "value"); val != "" {
		out.CurrentValue = cleanQuantity(val)
	}
}

func projectPDB(obj *unstructured.Unstructured) *PDBSummaryDetails {
	return &PDBSummaryDetails{
		MinAvailable:       extractIntOrPercent(obj.Object, "spec", "minAvailable"),
		MaxUnavailable:     extractIntOrPercent(obj.Object, "spec", "maxUnavailable"),
		CurrentHealthy:     clampInt32(nestedInt64(obj.Object, "status", "currentHealthy")),
		DesiredHealthy:     clampInt32(nestedInt64(obj.Object, "status", "desiredHealthy")),
		DisruptionsAllowed: clampInt32(nestedInt64(obj.Object, "status", "disruptionsAllowed")),
		ExpectedPods:       clampInt32(nestedInt64(obj.Object, "status", "expectedPods")),
	}
}

func extractIntOrPercent(root map[string]any, fields ...string) *IntOrPercentage {
	raw, found, err := unstructured.NestedFieldNoCopy(root, fields...)
	if err != nil || !found || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case int64:
		n := clampInt32(v)
		return &IntOrPercentage{Type: "integer", IntValue: &n}
	case int32:
		n := v
		return &IntOrPercentage{Type: "integer", IntValue: &n}
	case int:
		n := clampInt32(int64(v))
		return &IntOrPercentage{Type: "integer", IntValue: &n}
	case float64:
		n := clampInt32(int64(v))
		return &IntOrPercentage{Type: "integer", IntValue: &n}
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil
		}
		if percentToken.MatchString(s) {
			return &IntOrPercentage{Type: "percentage", Percentage: s}
		}
		if parsed, pErr := strconv.ParseInt(s, 10, 32); pErr == nil {
			n := int32(parsed)
			return &IntOrPercentage{Type: "integer", IntValue: &n}
		}
		return &IntOrPercentage{Type: "percentage", Percentage: RedactedValue}
	default:
		s := fmt.Sprint(v)
		if percentToken.MatchString(s) {
			return &IntOrPercentage{Type: "percentage", Percentage: s}
		}
		return &IntOrPercentage{Type: "percentage", Percentage: RedactedValue}
	}
}

// projectConfigMap exports ONLY key counts and immutability.
// Values, key names, binaryData bytes, and annotations (such as
// kubectl.kubernetes.io/last-applied-configuration) are never inspected or exported.
func projectConfigMap(obj *unstructured.Unstructured) (*ConfigMapSummaryDetails, string) {
	data, _, _ := unstructured.NestedMap(obj.Object, "data")
	binaryData, _, _ := unstructured.NestedMap(obj.Object, "binaryData")
	out := &ConfigMapSummaryDetails{
		KeyCount:       len(data),
		BinaryKeyCount: len(binaryData),
		TotalKeys:      len(data) + len(binaryData),
	}
	status := "Active"
	if imm, found, err := unstructured.NestedBool(obj.Object, "immutable"); err == nil && found {
		out.Immutable = &imm
		if imm {
			status = "Immutable"
		}
	}
	return out, status
}

func extractSafeConditions(root map[string]any, allowedTypes map[string]bool) []SafeCondition {
	rawConds, _, _ := unstructured.NestedSlice(root, "status", "conditions")
	if len(rawConds) == 0 {
		return nil
	}
	out := make([]SafeCondition, 0, min(len(rawConds), 16))
	for _, raw := range rawConds {
		if len(out) >= 16 {
			break
		}
		cm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		cType, _, _ := unstructured.NestedString(cm, "type")
		if allowedTypes != nil && !allowedTypes[cType] {
			continue
		}
		cStatus, _, _ := unstructured.NestedString(cm, "status")
		cReason, _, _ := unstructured.NestedString(cm, "reason")
		cleanType := cleanEnum(cType)
		if cleanType == "" {
			continue
		}
		out = append(out, SafeCondition{
			Type:   cleanType,
			Status: cleanConditionStatus(cStatus),
			Reason: cleanEnum(cReason),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cleanConditionStatus(raw string) string {
	switch strings.TrimSpace(raw) {
	case "True", "False", "Unknown":
		return strings.TrimSpace(raw)
	default:
		return "Unknown"
	}
}

func nestedMap(m map[string]any, fields ...string) map[string]any {
	if len(m) == 0 {
		return nil
	}
	out, _, _ := unstructured.NestedMap(m, fields...)
	return out
}

func nestedInt64(m map[string]any, fields ...string) int64 {
	v, _, _ := unstructured.NestedInt64(m, fields...)
	return v
}

func clampInt32(v int64) int32 {
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	if v < math.MinInt32 {
		return math.MinInt32
	}
	return int32(v)
}
