package export

import (
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"biebie-kube/internal/domain"
)

func extractAccessModes(rawModes []string) []string {
	if len(rawModes) == 0 {
		return nil
	}
	out := make([]string, 0, min(len(rawModes), 8))
	for i, m := range rawModes {
		if i >= 8 {
			break
		}
		if cleaned := cleanEnum(m); cleaned != "" {
			out = append(out, cleaned)
		}
	}
	return out
}

// projectPVC builds a safe PersistentVolumeClaim summary, gating volumeName on
// storage.persistentvolumes (+ cluster_scoped_inventory) and storageClassName on
// storage.storageclasses (+ cluster_scoped_inventory).
func projectPVC(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) *PVCSummaryDetails {
	phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
	cleanedPhase := cleanEnum(phase)
	if cleanedPhase == "" {
		cleanedPhase = "unknown"
	}
	modes, _, _ := unstructured.NestedStringSlice(obj.Object, "status", "accessModes")
	if len(modes) == 0 {
		modes, _, _ = unstructured.NestedStringSlice(obj.Object, "spec", "accessModes")
	}
	reqStorage, _, _ := unstructured.NestedString(obj.Object, "spec", "resources", "requests", "storage")
	capStorage, _, _ := unstructured.NestedString(obj.Object, "status", "capacity", "storage")
	volMode, _, _ := unstructured.NestedString(obj.Object, "spec", "volumeMode")

	out := &PVCSummaryDetails{
		Phase:            cleanedPhase,
		AccessModes:      extractAccessModes(modes),
		RequestedStorage: cleanQuantity(reqStorage),
		CapacityStorage:  cleanQuantity(capStorage),
		VolumeMode:       cleanEnum(volMode),
	}

	if scName, _, _ := unstructured.NestedString(obj.Object, "spec", "storageClassName"); scName != "" {
		if scope.allowKind(domain.KindStorageClass, "") {
			out.StorageClassName = cleanRequiredName(scName)
		} else {
			withheld.add("storageClassName")
		}
	}

	if volName, _, _ := unstructured.NestedString(obj.Object, "spec", "volumeName"); volName != "" {
		if scope.allowKind(domain.KindPersistentVolume, "") {
			out.VolumeName = cleanRequiredName(volName)
		} else {
			withheld.add("volumeName")
		}
	}
	return out
}

// projectPV builds a safe PersistentVolume summary.
// CSI volumeAttributes, volumeHandle, driver internals, NFS server/path, hostPath,
// and secretRef names are never accessed or exported. Claim identity requires BOTH
// storage.persistentvolumeclaims AND authorization for claimRef.namespace.
func projectPV(obj *unstructured.Unstructured, scope ProjectionScope, withheld *withheldSet) *PVSummaryDetails {
	phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
	cleanedPhase := cleanEnum(phase)
	if cleanedPhase == "" {
		cleanedPhase = "unknown"
	}
	modes, _, _ := unstructured.NestedStringSlice(obj.Object, "spec", "accessModes")
	capStorage, _, _ := unstructured.NestedString(obj.Object, "spec", "capacity", "storage")
	reclaim, _, _ := unstructured.NestedString(obj.Object, "spec", "persistentVolumeReclaimPolicy")
	volMode, _, _ := unstructured.NestedString(obj.Object, "spec", "volumeMode")

	out := &PVSummaryDetails{
		Phase:           cleanedPhase,
		CapacityStorage: cleanQuantity(capStorage),
		AccessModes:     extractAccessModes(modes),
		ReclaimPolicy:   cleanEnum(reclaim),
		VolumeMode:      cleanEnum(volMode),
	}

	if scName, _, _ := unstructured.NestedString(obj.Object, "spec", "storageClassName"); scName != "" {
		if scope.allowKind(domain.KindStorageClass, "") {
			out.StorageClassName = cleanRequiredName(scName)
		} else {
			withheld.add("storageClassName")
		}
	}

	if claimMap := nestedMap(obj.Object, "spec", "claimRef"); len(claimMap) > 0 {
		cKind, _, _ := unstructured.NestedString(claimMap, "kind")
		if cKind == "" {
			cKind = "PersistentVolumeClaim"
		}
		cNS, _, _ := unstructured.NestedString(claimMap, "namespace")
		cName, _, _ := unstructured.NestedString(claimMap, "name")
		cVer, _, _ := unstructured.NestedString(claimMap, "apiVersion")
		if cName != "" || cNS != "" {
			resolved, ok := scope.resolveObject(cVer, cKind, cNS)
			if ok && resolved.Kind == domain.KindPersistentVolumeClaim && cName != "" && cNS != "" {
				out.ClaimRef = &ResourceLink{
					Kind:      string(domain.KindPersistentVolumeClaim),
					Namespace: cleanRequiredName(cNS),
					Name:      cleanRequiredName(cName),
				}
			} else {
				withheld.add("claimRef")
			}
		}
	}

	return out
}

// projectStorageClass exports safe StorageClass fields only.
// The parameters map, mountOptions, and raw annotations are strictly omitted.
func projectStorageClass(obj *unstructured.Unstructured) (*StorageClassSummaryDetails, string) {
	prov, _, _ := unstructured.NestedString(obj.Object, "provisioner")
	cleanedProv := cleanEnum(prov)
	if cleanedProv == "" {
		cleanedProv = "unknown"
	}
	reclaim, _, _ := unstructured.NestedString(obj.Object, "reclaimPolicy")
	bindingMode, _, _ := unstructured.NestedString(obj.Object, "volumeBindingMode")

	out := &StorageClassSummaryDetails{
		Provisioner:       cleanedProv,
		ReclaimPolicy:     cleanEnum(reclaim),
		VolumeBindingMode: cleanEnum(bindingMode),
	}
	if exp, found, err := unstructured.NestedBool(obj.Object, "allowVolumeExpansion"); err == nil && found {
		out.AllowVolumeExpansion = &exp
	}

	if anns := obj.GetAnnotations(); anns != nil {
		if strings.TrimSpace(anns["storageclass.kubernetes.io/is-default-class"]) == "true" ||
			strings.TrimSpace(anns["storageclass.beta.kubernetes.io/is-default-class"]) == "true" {
			out.IsDefault = true
		}
	}

	status := "Active"
	if out.IsDefault {
		status = "Default"
	}
	return out, status
}

func projectNamespace(obj *unstructured.Unstructured) *NamespaceSummaryDetails {
	phase, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
	cleanedPhase := cleanEnum(phase)
	if cleanedPhase == "" {
		cleanedPhase = "unknown"
	}
	return &NamespaceSummaryDetails{
		Phase: cleanedPhase,
	}
}
