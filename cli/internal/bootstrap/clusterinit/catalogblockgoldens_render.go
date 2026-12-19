package clusterinit

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

func catalogSelectionLayerName(family string) string {
	return "catalog-" + strings.ReplaceAll(family, ".", "-") + "-selection"
}

func writeCatalogBlockGoldens(fleet, target string, options catalogBlockOptions, out io.Writer) error {
	if len(options.candidates) == 0 && options.previous == nil {
		return nil
	}
	cluster := filepath.Join(fleet, "clusters", target)
	clusterIndex := filepath.Join(cluster, "kustomization.yaml")
	unlock, err := lockFile(sopsLockPath(clusterIndex))
	if err != nil {
		return err
	}
	defer unlock()
	var updates []string
	if options.previous != nil {
		var err error
		options.candidates, updates, err = resolveCatalogMove(fleet, target, *options.previous, options.profile)
		if err != nil {
			return err
		}
	}
	layers, err := readVMStorageFluxLayers(cluster, options.profile.dependency)
	if err != nil {
		return err
	}
	storageLayer, storageBody, err := options.profile.storageLayer(fleet, layers)
	if err != nil {
		return err
	}
	items := make(map[string][]byte)
	var resources []string
	overlay := filepath.Join(cluster, catalogBlockGoldensOverlay)
	// The original and in-cluster converter layers already own the
	// namespace on installations that deployed either legacy pipeline.
	if layers["rbd-vm-block-import"].path == "" && layers["rbd-vm-block"].path == "" {
		base, err := filepath.Rel(overlay, filepath.Join(fleet, catalogBlockGoldensBase, "base"))
		if err != nil {
			return err
		}
		resources = append(resources, filepath.ToSlash(base))
	}
	if storageLayer != "" {
		resources = append(resources, storageLayer)
		items[storageLayer] = storageBody
	}
	if options.fresh && options.profile.external && layers["rbd-vm-base"].path == "" {
		// The legacy RBD base normally provides this namespace. A new
		// external-storage installation also needs it for GoldenImageSelections.
		ns := managedResource("v1", "Namespace", "golden-images", "")
		metadata := ns["metadata"].(managedObject)
		metadata["labels"] = managedObject{"kube-dc.com/system": "true", "kube-dc.com/system-component": "golden-images"}
		metadata["annotations"] = managedObject{"kustomize.toolkit.fluxcd.io/prune": "disabled"}
		items["selection-namespace.yaml"], err = marshalManagedObjects(ns)
		if err != nil {
			return err
		}
		resources = append(resources, "selection-namespace.yaml")
	}
	for _, candidate := range options.candidates {
		layer := "rollout-" + candidate.name + ".yaml"
		if err := renderCatalogBlockCandidate(target, candidate, layer, items); err != nil {
			return err
		}
		resources = append(resources, layer)
		if len(candidate.selectBody) != 0 {
			resources = append(resources, catalogSelectionLayerName(candidate.family)+".yaml")
		}
	}
	// Only the checked family pointers are mutable. A selection waits for
	// its new snapshot, and every previous import stays in the inventory.
	replacements := make(map[string][]byte)
	for _, path := range updates {
		replacements[path] = items[path]
		delete(items, path)
	}
	if err := writeImmutableVMOverlay(overlay, items, resources); err != nil {
		return err
	}
	if err := patchVMOverlayResources(clusterIndex, []string{catalogBlockGoldensOverlay}); err != nil {
		return err
	}
	if options.previous != nil {
		if err := wireProjectCatalogPlacement(cluster); err != nil {
			return err
		}
		for _, path := range updates {
			if err := atomicWrite(filepath.Join(overlay, path), replacements[path], 0o644); err != nil {
				return err
			}
		}
	}
	if out != nil {
		for _, c := range options.candidates {
			fmt.Fprintf(out, "Prepared %s Block golden %s/%s for %s.\n", c.family, catalogBlockNamespace, c.name, target)
			if c.selectsOther != "" {
				fmt.Fprintf(out, "Kept the Fleet's %s Block selection of %s; it does not select %s.\n", c.family, c.selectsOther, c.name)
			}
		}
	}
	return nil
}

func renderCatalogBlockCandidate(target string, c catalogBlockCandidate, filename string, files map[string][]byte) error {
	path := "./clusters/" + target + "/" + catalogBlockGoldensOverlay + "/" + c.name
	importName, snapName := c.name+"-import", c.name+"-snapshot"
	importLayer := managedFluxLayer(importName, path+"/import", c.profile.importDependencies(true))
	c.setImportHealth(importLayer["spec"].(managedObject))
	snapLayer := managedFluxLayer(snapName, path+"/snapshot", []string{importName})
	snap := snapLayer["spec"].(managedObject)
	snap["healthChecks"] = []managedObject{managedHealthCheck(managedSnapshotAPI, "VolumeSnapshot", c.name, catalogBlockNamespace)}
	snap["healthCheckExprs"] = []managedObject{{
		"apiVersion": managedSnapshotAPI, "kind": "VolumeSnapshot",
		"current": fmt.Sprintf("has(status.readyToUse) && status.readyToUse && has(status.boundVolumeSnapshotContentName) && status.boundVolumeSnapshotContentName != '' && spec.volumeSnapshotClassName == %q && has(spec.source.persistentVolumeClaimName) && spec.source.persistentVolumeClaimName == %q", c.profile.snapshot, c.name),
	}}
	if err := writeCatalogLeaf(files, c.name, "import", "datavolume.yaml", c.importBody); err != nil {
		return err
	}
	if err := writeCatalogLeaf(files, c.name, "snapshot", "volumesnapshot.yaml", c.snapshotBody); err != nil {
		return err
	}
	if len(c.selectBody) != 0 {
		selectionName := catalogSelectionLayerName(c.family)
		// A selection of this candidate lives with it and waits for its
		// snapshot. An operator's selection of another image is keyed by family
		// instead, so removing this candidate never removes it.
		leaf, waitFor := c.name, []string{snapName}
		if c.selectsOther != "" {
			leaf, waitFor = selectionName, nil
		}
		if err := writeCatalogLeaf(files, leaf, "selection", "selection.yaml", c.selectBody); err != nil {
			return err
		}
		selectionLayer := managedFluxLayer(selectionName, "./clusters/"+target+"/"+catalogBlockGoldensOverlay+"/"+leaf+"/selection", waitFor)
		selectionLayer["spec"].(managedObject)["prune"] = true
		selectionLayer["spec"].(managedObject)["deletionPolicy"] = "Delete"
		selection, err := marshalManagedObjects(selectionLayer)
		if err != nil {
			return err
		}
		files[selectionName+".yaml"] = selection
	}
	doc, err := marshalManagedObjects(importLayer, snapLayer)
	if err != nil {
		return err
	}
	files[filename] = doc
	return nil
}

func writeCatalogLeaf(files map[string][]byte, candidate, stage, filename string, body []byte) error {
	index, err := marshalManagedObjects(managedResourceList([]string{filename}))
	if err != nil {
		return err
	}
	files[filepath.Join(candidate, stage, "kustomization.yaml")] = index
	files[filepath.Join(candidate, stage, filename)] = body
	return nil
}

func (c catalogBlockCandidate) setImportHealth(spec managedObject) {
	spec["healthChecks"] = []managedObject{
		managedHealthCheck(managedDVAPI, "DataVolume", c.name, catalogBlockNamespace),
		managedHealthCheck("v1", "PersistentVolumeClaim", c.name, catalogBlockNamespace),
		managedHealthCheck(managedDVAPI, "StorageProfile", c.profile.class, ""),
		managedHealthCheck(managedStorageAPI, "StorageClass", c.profile.class, ""),
		managedHealthCheck(managedSnapshotAPI, "VolumeSnapshotClass", c.profile.snapshot, ""),
	}
	dvCurrent := fmt.Sprintf("has(status.phase) && status.phase == 'Succeeded' && has(status.claimName) && status.claimName == %q && has(spec.source)", c.name)
	dvCurrent += fmt.Sprintf(" && has(spec.source.%s) && spec.source.%s.url == %q", c.sourceKind, c.sourceKind, c.sourceURL)
	pvcCurrent := fmt.Sprintf("has(status.phase) && status.phase == 'Bound' && spec.volumeMode == 'Block' && spec.accessModes == ['ReadWriteMany'] && spec.storageClassName == %q", c.profile.class)
	pvcCurrent += " && has(metadata.annotations) && 'cdi.kubevirt.io/createdForDataVolume' in metadata.annotations"
	pvcCurrent += fmt.Sprintf(" && has(metadata.ownerReferences) && metadata.ownerReferences.exists(ref, ref.apiVersion == %q && ref.kind == 'DataVolume' && ref.name == %q && has(ref.controller) && ref.controller && ref.uid == metadata.annotations['cdi.kubevirt.io/createdForDataVolume'])", managedDVAPI, c.name)
	if c.httpChecksum != "" {
		dvCurrent += fmt.Sprintf(" && has(spec.source.http.checksum) && spec.source.http.checksum == %q", c.httpChecksum)
		pvcCurrent += fmt.Sprintf(" && 'cdi.kubevirt.io/storage.import.checksum' in metadata.annotations && metadata.annotations['cdi.kubevirt.io/storage.import.checksum'] == %q", c.httpChecksum)
	}
	spec["healthCheckExprs"] = []managedObject{
		{"apiVersion": managedDVAPI, "kind": "DataVolume", "current": dvCurrent, "failed": "has(status.phase) && status.phase == 'Failed'"},
		{"apiVersion": "v1", "kind": "PersistentVolumeClaim", "current": pvcCurrent},
		{"apiVersion": managedDVAPI, "kind": "StorageProfile", "current": preparedVMBlockStorageHealth},
		{"apiVersion": managedStorageAPI, "kind": "StorageClass", "current": c.profile.classHealth()},
		{"apiVersion": managedSnapshotAPI, "kind": "VolumeSnapshotClass", "current": fmt.Sprintf("driver == %q && deletionPolicy == 'Retain'", c.profile.driver)},
	}
}
