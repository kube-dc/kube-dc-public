package clusterinit

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	managedDVAPI       = "cdi.kubevirt.io/v1beta1"
	managedSnapshotAPI = "snapshot.storage.k8s.io/v1"
	managedStorageAPI  = "storage.k8s.io/v1"
	managedContentSHA  = "security.kube-dc.com/vm-ssh-image-content-sha256"
	managedOCISHA      = "security.kube-dc.com/vm-ssh-oci-sha256"
)

func renderManagedSSHImage(files map[string][]byte, image managedSSHImage, rollout, importPath, snapshotPath, fluxPath string, profile preparedVMStorage) error {
	name := image.name(profile)
	checksum := image.Source.HTTP.Checksum
	_, digest, _ := strings.Cut(image.Image, "@sha256:")
	annotations := managedObject{managedContentSHA: strings.TrimPrefix(checksum, "sha256:"), managedOCISHA: digest}
	dv := managedResource(managedDVAPI, "DataVolume", name, managedSSHNamespace)
	dv["metadata"].(managedObject)["annotations"] = managedObject{
		managedContentSHA:                                  annotations[managedContentSHA],
		managedOCISHA:                                      annotations[managedOCISHA],
		"cdi.kubevirt.io/storage.usePopulator":             "false",
		"cdi.kubevirt.io/storage.bind.immediate.requested": "true",
		"cdi.kubevirt.io/allowClaimAdoption":               "false",
	}
	http := managedObject{"url": image.Source.HTTP.URL, "checksum": checksum}
	if image.Source.HTTP.CertConfigMap != "" {
		http["certConfigMap"] = image.Source.HTTP.CertConfigMap
	}
	if image.Source.HTTP.SecretRef != "" {
		http["secretRef"] = image.Source.HTTP.SecretRef
	}
	dv["spec"] = managedObject{
		"contentType": "kubevirt",
		"source":      managedObject{"http": http},
		"storage": managedObject{
			"volumeMode": "Block", "accessModes": []string{"ReadWriteMany"}, "storageClassName": profile.class,
			"resources": managedObject{"requests": managedObject{"storage": fmt.Sprintf("%dGi", image.MinimumGiB)}},
		},
	}
	snapshot := managedResource(managedSnapshotAPI, "VolumeSnapshot", name, managedSSHNamespace)
	snapshot["metadata"].(managedObject)["annotations"] = annotations
	snapshot["spec"] = managedObject{
		"volumeSnapshotClassName": profile.snapshot,
		"source":                  managedObject{"persistentVolumeClaimName": name},
	}

	importLayer := managedFluxLayer(name+"-import", fluxPath+"/import", profile.importDependencies(false))
	setManagedImageImportHealth(importLayer["spec"].(managedObject), name, image.Source.HTTP.URL, checksum, profile)
	snapshotLayer := managedFluxLayer(name+"-snapshot", fluxPath+"/snapshot", []string{name + "-import"})
	snapshotSpec := snapshotLayer["spec"].(managedObject)
	snapshotSpec["healthChecks"] = []managedObject{managedHealthCheck(managedSnapshotAPI, "VolumeSnapshot", name, managedSSHNamespace)}
	snapshotSpec["healthCheckExprs"] = []managedObject{{
		"apiVersion": managedSnapshotAPI, "kind": "VolumeSnapshot",
		"current": fmt.Sprintf("has(status.readyToUse) && status.readyToUse && has(status.boundVolumeSnapshotContentName) && status.boundVolumeSnapshotContentName != '' && spec.volumeSnapshotClassName == %q && has(spec.source.persistentVolumeClaimName) && spec.source.persistentVolumeClaimName == %q", profile.snapshot, name),
	}}

	for path, objects := range map[string][]managedObject{
		rollout: {importLayer, snapshotLayer},
		filepath.Join(importPath, "kustomization.yaml"):    {managedResourceList([]string{"datavolume.yaml"})},
		filepath.Join(importPath, "datavolume.yaml"):       {dv},
		filepath.Join(snapshotPath, "kustomization.yaml"):  {managedResourceList([]string{"volumesnapshot.yaml"})},
		filepath.Join(snapshotPath, "volumesnapshot.yaml"): {snapshot},
	} {
		body, err := marshalManagedObjects(objects...)
		if err != nil {
			return err
		}
		files[path] = body
	}
	return nil
}

func setManagedImageImportHealth(spec managedObject, name, url, checksum string, profile preparedVMStorage) {
	spec["healthChecks"] = []managedObject{
		managedHealthCheck(managedDVAPI, "DataVolume", name, managedSSHNamespace),
		managedHealthCheck("v1", "PersistentVolumeClaim", name, managedSSHNamespace),
		managedHealthCheck(managedStorageAPI, "StorageClass", profile.class, ""),
		managedHealthCheck(managedSnapshotAPI, "VolumeSnapshotClass", profile.snapshot, ""),
	}
	spec["healthCheckExprs"] = []managedObject{
		{
			"apiVersion": managedDVAPI, "kind": "DataVolume",
			"current": fmt.Sprintf("has(status.phase) && status.phase == 'Succeeded' && has(status.claimName) && status.claimName == %q && has(spec.source) && has(spec.source.http) && spec.source.http.url == %q && has(spec.source.http.checksum) && spec.source.http.checksum == %q", name, url, checksum),
			"failed":  "has(status.phase) && status.phase == 'Failed'",
		},
		{
			"apiVersion": "v1", "kind": "PersistentVolumeClaim",
			"current": fmt.Sprintf("has(status.phase) && status.phase == 'Bound' && spec.volumeMode == 'Block' && spec.accessModes == ['ReadWriteMany'] && spec.storageClassName == %q && has(metadata.annotations) && 'cdi.kubevirt.io/storage.import.checksum' in metadata.annotations && metadata.annotations['cdi.kubevirt.io/storage.import.checksum'] == %q && 'cdi.kubevirt.io/createdForDataVolume' in metadata.annotations && has(metadata.ownerReferences) && metadata.ownerReferences.exists(ref, ref.apiVersion == '%s' && ref.kind == 'DataVolume' && ref.name == %q && has(ref.controller) && ref.controller && ref.uid == metadata.annotations['cdi.kubevirt.io/createdForDataVolume'])", profile.class, checksum, managedDVAPI, name),
		},
		{"apiVersion": managedStorageAPI, "kind": "StorageClass", "current": profile.classHealth()},
		{"apiVersion": managedSnapshotAPI, "kind": "VolumeSnapshotClass", "current": fmt.Sprintf("driver == %q && deletionPolicy == 'Retain'", profile.driver)},
	}
	if profile.external {
		spec["healthChecks"] = append(spec["healthChecks"].([]managedObject), managedHealthCheck(managedDVAPI, "StorageProfile", profile.class, ""))
		spec["healthCheckExprs"] = append(spec["healthCheckExprs"].([]managedObject), managedObject{
			"apiVersion": managedDVAPI, "kind": "StorageProfile",
			"current": preparedVMBlockStorageHealth,
		})
	}
}

func managedHealthCheck(api, kind, name, namespace string) managedObject {
	ref := managedObject{"apiVersion": api, "kind": kind, "name": name}
	if namespace != "" {
		ref["namespace"] = namespace
	}
	return ref
}
