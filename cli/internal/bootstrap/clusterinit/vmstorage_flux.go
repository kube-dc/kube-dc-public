package clusterinit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/yaml"
)

func readFleetObjects(path string) ([]unstructured.Unstructured, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeFleetObjects(path, body)
}

func decodeFleetObjects(path string, body []byte) ([]unstructured.Unstructured, error) {
	decoder := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(body), 4096)
	var objects []unstructured.Unstructured
	for {
		var data map[string]any
		if err := decoder.Decode(&data); errors.Is(err, io.EOF) {
			return objects, nil
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if len(data) != 0 {
			objects = append(objects, unstructured.Unstructured{Object: data})
		}
	}
}

func fleetResourceString(obj unstructured.Unstructured, keys ...string) string {
	value, _, _ := unstructured.NestedString(obj.Object, keys...)
	return value
}

type vmStorageFluxLayer struct {
	path      string
	suspended bool
}

func readVMStorageFluxLayers(clusterDir, dependency string) (map[string]vmStorageFluxLayer, error) {
	root := filepath.Join(clusterDir, "kustomization.yaml")
	layers := make(map[string]vmStorageFluxLayer)
	if err := readVMStorageLayerIndex(root, layers, make(map[string]bool), dependency); err != nil {
		return nil, err
	}
	return layers, nil
}

func readVMStorageLayerIndex(path string, layers map[string]vmStorageFluxLayer, seen map[string]bool, dependency string) error {
	if seen[path] {
		return nil
	}
	seen[path] = true
	objects, err := readFleetObjects(path)
	if err != nil {
		return err
	}
	if len(objects) != 1 {
		return fmt.Errorf("%s must contain one Kustomize index", path)
	}
	resources, _, err := unstructured.NestedStringSlice(objects[0].Object, "resources")
	if err != nil {
		return fmt.Errorf("read Kustomize resources in %s: %w", path, err)
	}
	for _, resource := range resources {
		if !filepath.IsLocal(resource) || strings.Contains(resource, "://") || strings.HasSuffix(resource, ".enc.yaml") {
			continue
		}
		resourcePath := filepath.Join(filepath.Dir(path), resource)
		if !strings.HasSuffix(resource, ".yaml") && !strings.HasSuffix(resource, ".yml") {
			// Standard targets keep prerequisites in direct manifests or VM
			// overlays. A site can also group its CSI provider in a local index.
			index := filepath.Join(resourcePath, "kustomization.yaml")
			if filepath.Clean(resource) != managedSSHImagesOverlay && filepath.Clean(resource) != catalogBlockGoldensOverlay {
				if dependency == "rbd-vm-base" {
					continue
				}
				if _, err := os.Stat(index); errors.Is(err, os.ErrNotExist) {
					continue
				} else if err != nil {
					return err
				}
			}
			if err := readVMStorageLayerIndex(index, layers, seen, dependency); err != nil {
				return err
			}
			continue
		}
		docs, err := readFleetObjects(resourcePath)
		if err != nil {
			return err
		}
		for _, obj := range docs {
			if obj.GetAPIVersion() != fluxKustomizeAPI || obj.GetKind() != "Kustomization" || obj.GetNamespace() != "flux-system" {
				continue
			}
			name := obj.GetName()
			switch name {
			case dependency, "platform", "infra-object-storage", "cdi-block-device-access", "rbd-vm-base", "rbd-vm-block", "rbd-vm-block-import":
				if _, duplicate := layers[name]; duplicate {
					return fmt.Errorf("VM storage: multiple Kustomizations own Flux layer %s", name)
				}
				suspended, _, _ := unstructured.NestedBool(obj.Object, "spec", "suspend")
				layers[name] = vmStorageFluxLayer{path: fleetResourceString(obj, "spec", "path"), suspended: suspended}
			}
		}
	}
	return nil
}
