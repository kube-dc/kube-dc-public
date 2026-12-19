package clusterinit

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/version"
)

const (
	catalogBlockGoldensOverlay = "catalog-block-goldens"
	catalogBlockGoldensBase    = "platform/" + catalogBlockGoldensOverlay
	catalogBlockNamespace      = "golden-images-block"
	catalogCandidateFamily     = "kube-dc.com/golden-candidate-family"
	catalogReleaseDigest       = "kube-dc.com/golden-release-digest"
	catalogBlockSC             = managedSSHStorageClass
	catalogBlockVSC            = managedSSHSnapshotClass
)

type catalogBlockOptions struct {
	profile    preparedVMStorage
	previous   *preparedVMStorage
	families   []string
	required   bool
	fresh      bool
	candidates []catalogBlockCandidate
	skipped    string
}

type catalogBlockCandidate struct {
	profile       preparedVMStorage
	releaseDigest string
	family        string
	name          string
	sourceKind    string
	sourceURL     string
	httpChecksum  string
	importBody    []byte
	snapshotBody  []byte
	selectBody    []byte
	// selectsOther is set when the Fleet's selection names another snapshot:
	// the operator chose that image, so the selection is kept as written and
	// does not wait for this candidate.
	selectsOther string
}

func (o *InitOptions) vmCatalogBlockOptions() *catalogBlockOptions {
	mode := o.VMStorageMode
	if !o.supportsPreparedVMStorage() || (mode != VMStorageAuto && mode != VMStorageSharedRBDLiveMigration) {
		return nil
	}
	profile, _ := preparedVMStorageFrom(o.Sets)
	return &catalogBlockOptions{
		profile:  profile,
		families: canonicalGoldens(o.VMGoldensBlock),
		required: mode == VMStorageSharedRBDLiveMigration || len(o.VMGoldensBlock) != 0,
		fresh:    true,
	}
}

// PrepareCatalogBlockGoldens adds immutable image candidates to one existing
// target's local overlay. An existing target's image selections are separate.
func PrepareCatalogBlockGoldens(fleet, target string, families []string, out io.Writer) error {
	if err := ValidateClusterNameField(target); err != nil {
		return fmt.Errorf("Block golden catalog: invalid Fleet target: %w", err)
	}
	if err := refuseManagedLinks(fleet, target); err != nil {
		return err
	}
	profile, err := targetPreparedVMStorage(fleet, target)
	if err != nil {
		return err
	}
	options := catalogBlockOptions{profile: profile, families: canonicalGoldens(families), required: true}
	if err := options.resolve(fleet, target); err != nil {
		return err
	}
	if err := checkCatalogFluxCEL(filepath.Join(fleet, "clusters", target, "flux-system", "gotk-components.yaml")); err != nil {
		return err
	}
	return writeCatalogBlockGoldens(fleet, target, options, out)
}

func catalogDefaultInventory(fleet, target string, families []string) ([]string, error) {
	if len(families) != 0 {
		for _, family := range families {
			if !vmGoldenNameRegex.MatchString(family) {
				return nil, fmt.Errorf("invalid Block golden family %q", family)
			}
		}
		return families, nil
	}
	seen := map[string]bool{}
	for _, leaf := range []string{"import", "snapshot"} {
		for _, scope := range []string{"os", target} {
			if err := addCatalogScopeFamilies(fleet, leaf, scope, seen); err != nil {
				return nil, err
			}
		}
	}
	families = make([]string, 0, len(seen))
	for family := range seen {
		families = append(families, family)
	}
	sort.Strings(families)
	return families, nil
}

func addCatalogScopeFamilies(fleet, leaf, scope string, seen map[string]bool) error {
	entries, err := os.ReadDir(filepath.Join(fleet, catalogBlockGoldensBase, leaf, scope))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".yaml") {
			family := strings.TrimSuffix(entry.Name(), ".yaml")
			if !vmGoldenNameRegex.MatchString(family) {
				return fmt.Errorf("invalid Block golden family %q", family)
			}
			seen[family] = true
		}
	}
	return nil
}

func blockCatalogPair(fleet, target, family string) (string, string, error) {
	root := filepath.Join(fleet, catalogBlockGoldensBase)
	for _, scope := range []string{target, "os"} {
		source := filepath.Join(root, "import", scope, family+".yaml")
		snapshot := filepath.Join(root, "snapshot", scope, family+".yaml")
		_, sourceErr := os.Stat(source)
		_, snapshotErr := os.Stat(snapshot)
		switch {
		case errors.Is(sourceErr, os.ErrNotExist) && errors.Is(snapshotErr, os.ErrNotExist):
			continue
		case sourceErr == nil && snapshotErr == nil:
			return source, snapshot, nil
		default:
			return "", "", fmt.Errorf("Block golden family %s requires a matched import and snapshot in %s: %w", family, scope, errors.Join(sourceErr, snapshotErr))
		}
	}
	return "", "", fmt.Errorf("no Block golden candidate for family %q in the selected Fleet starter", family)
}

func (o *catalogBlockOptions) resolve(fleet, target string) error {
	o.candidates = nil
	o.skipped = ""
	if _, err := os.Stat(filepath.Join(fleet, catalogBlockGoldensBase, "base", "kustomization.yaml")); err != nil {
		if !o.required && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("Block golden catalog needs the %s component in the Fleet starter: %w", catalogBlockGoldensBase, err)
	}
	families, err := catalogDefaultInventory(fleet, target, o.families)
	if err != nil {
		return err
	}
	if len(families) == 0 {
		if !o.required {
			return nil
		}
		return fmt.Errorf("the selected Fleet starter has no Block golden catalog candidates")
	}
	if o.fresh {
		if err := checkCatalogBootstrapFlux(fleet, target); err != nil {
			if o.required {
				return err
			}
			o.skipped = err.Error()
			return nil
		}
	}
	for _, family := range families {
		candidate, err := readBlockCatalogCandidate(fleet, target, family, o.fresh, o.profile)
		if err != nil {
			return fmt.Errorf("Block golden family %s: %w", family, err)
		}
		o.candidates = append(o.candidates, candidate)
	}
	return nil
}

func readSingleFleetObject(path, api, kind string) (unstructured.Unstructured, []byte, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return unstructured.Unstructured{}, nil, err
	}
	objects, err := decodeFleetObjects(path, body)
	if err != nil {
		return unstructured.Unstructured{}, nil, err
	}
	if len(objects) != 1 || objects[0].GetAPIVersion() != api || objects[0].GetKind() != kind {
		return unstructured.Unstructured{}, nil, fmt.Errorf("%s must contain one %s %s", path, api, kind)
	}
	return objects[0], body, nil
}

func readBlockCatalogCandidate(fleet, target, family string, fresh bool, profile preparedVMStorage) (catalogBlockCandidate, error) {
	importPath, snapshotPath, err := blockCatalogPair(fleet, target, family)
	if err != nil {
		return catalogBlockCandidate{}, err
	}
	dv, importBody, err := readSingleFleetObject(importPath, managedDVAPI, "DataVolume")
	if err != nil {
		return catalogBlockCandidate{}, err
	}
	snapshot, snapshotBody, err := readSingleFleetObject(snapshotPath, managedSnapshotAPI, "VolumeSnapshot")
	if err != nil {
		return catalogBlockCandidate{}, err
	}
	digest, name := snapshot.GetAnnotations()[catalogReleaseDigest], snapshot.GetName()
	expectedName := "catalog-" + strings.ReplaceAll(family, ".", "-") + "-"
	sourceClass := fleetResourceString(dv, "spec", "storage", "storageClassName")
	snapshotClass := fleetResourceString(snapshot, "spec", "volumeSnapshotClassName")
	// Common release templates use the original Ceph pair. Site-scoped templates
	// may already declare the exact external pair selected by the operator.
	matchedClasses := (sourceClass == catalogBlockSC && snapshotClass == catalogBlockVSC) ||
		(profile.external && sourceClass == profile.class && snapshotClass == profile.snapshot)
	if !managedDigest.MatchString(digest) || name != expectedName+strings.TrimPrefix(digest, "sha256:")[:16] ||
		len(validation.IsDNS1123Label(name+"-snapshot")) != 0 ||
		dv.GetNamespace() != catalogBlockNamespace || snapshot.GetNamespace() != catalogBlockNamespace ||
		dv.GetName() != name || dv.GetAnnotations()[catalogReleaseDigest] != digest ||
		snapshot.GetLabels()[catalogCandidateFamily] != family ||
		snapshot.GetLabels()["kube-dc.com/golden-mode"] != "Block" ||
		snapshot.GetLabels()["kube-dc.com/golden-os"] != "" ||
		snapshot.GetAnnotations()["kube-dc.com/os-family-id"] != "" ||
		snapshot.GetLabels()["kube-dc.com/golden-active"] != "" ||
		strings.TrimSpace(snapshot.GetAnnotations()["kube-dc.com/os-name"]) == "" ||
		fleetResourceString(snapshot, "spec", "source", "persistentVolumeClaimName") != name ||
		!matchedClasses {
		return catalogBlockCandidate{}, fmt.Errorf("expected a protected, digest-named Block candidate and Retain snapshot for its exact DataVolume")
	}
	modes, _, _ := unstructured.NestedStringSlice(dv.Object, "spec", "storage", "accessModes")
	if fleetResourceString(dv, "spec", "storage", "volumeMode") != "Block" ||
		len(modes) != 1 || modes[0] != "ReadWriteMany" || dv.GetAnnotations()["cdi.kubevirt.io/storage.usePopulator"] != "false" {
		return catalogBlockCandidate{}, fmt.Errorf("expected direct RWX Block CDI import to %s", sourceClass)
	}
	candidate := catalogBlockCandidate{releaseDigest: digest, profile: profile, family: family, name: name, importBody: importBody, snapshotBody: snapshotBody}
	if err := candidate.readSource(dv, digest); err != nil {
		return catalogBlockCandidate{}, err
	}
	if profile.external {
		if err := candidate.useExternalStorage(dv, snapshot); err != nil {
			return catalogBlockCandidate{}, err
		}
	}
	if fresh {
		candidate.selectBody, err = blockCatalogSelection(fleet, target, &candidate, name)
		if err != nil {
			return catalogBlockCandidate{}, err
		}
	}
	return candidate, nil
}

// A second storage profile gets a new PVC and snapshot even for identical
// guest bytes. Source manifests and the reviewed full digest remain unchanged.
func (c *catalogBlockCandidate) useExternalStorage(dv, snapshot unstructured.Unstructured) error {
	key := sha256.Sum256([]byte(strings.Join([]string{c.family, c.releaseDigest, c.profile.driver, c.profile.class, c.profile.snapshot}, "\n")))
	slug := strings.ReplaceAll(c.family, ".", "-")
	c.name = fmt.Sprintf("catalog-%s-%x", strings.TrimRight(slug[:min(len(slug), 18)], "-"), key[:12])
	dv.SetName(c.name)
	snapshot.SetName(c.name)
	if err := unstructured.SetNestedField(dv.Object, c.profile.class, "spec", "storage", "storageClassName"); err != nil {
		return err
	}
	if err := unstructured.SetNestedField(snapshot.Object, c.profile.snapshot, "spec", "volumeSnapshotClassName"); err != nil {
		return err
	}
	if err := unstructured.SetNestedField(snapshot.Object, c.name, "spec", "source", "persistentVolumeClaimName"); err != nil {
		return err
	}
	var err error
	c.importBody, err = marshalManagedObjects(dv.Object)
	if err != nil {
		return err
	}
	c.snapshotBody, err = marshalManagedObjects(snapshot.Object)
	return err
}

func (c *catalogBlockCandidate) readSource(dv unstructured.Unstructured, digest string) error {
	source, _, err := unstructured.NestedMap(dv.Object, "spec", "source")
	if err != nil || len(source) != 1 {
		return fmt.Errorf("expected exactly one CDI registry or HTTP source")
	}
	switch {
	case source["registry"] != nil:
		c.sourceKind = "registry"
		c.sourceURL = fleetResourceString(dv, "spec", "source", "registry", "url")
		ref, sum, pinned := strings.Cut(c.sourceURL, "@")
		if !pinned || !strings.HasPrefix(ref, "docker://") || sum != digest {
			return fmt.Errorf("registry source must use the candidate OCI digest")
		}
	case source["http"] != nil:
		c.sourceKind = "http"
		c.sourceURL = fleetResourceString(dv, "spec", "source", "http", "url")
		c.httpChecksum = fleetResourceString(dv, "spec", "source", "http", "checksum")
		u, err := url.Parse(c.sourceURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Path == "" || u.User != nil ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || c.httpChecksum != digest {
			return fmt.Errorf("HTTP source must use HTTPS and the candidate SHA-256 checksum")
		}
	default:
		return fmt.Errorf("expected a CDI registry or HTTP source")
	}
	return nil
}

// blockCatalogSelection reads the Fleet's Block selection for the family.
// Platform admins own image selection: a selection that names another
// snapshot, or records a different or no release digest, is kept as written.
// Only a file that is not a Block selection for this family in golden-images,
// with a snapshotName, is refused.
func blockCatalogSelection(fleet, target string, c *catalogBlockCandidate, reviewedName string) ([]byte, error) {
	for _, scope := range []string{target, "os"} {
		path := filepath.Join(fleet, catalogBlockGoldensBase, "selection", scope, c.family+".yaml")
		selection, body, err := readSingleFleetObject(path, "kube-dc.com/v1", "GoldenImageSelection")
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		selected := fleetResourceString(selection, "spec", "snapshotName")
		// Exact "Block": the CRD enum refuses any other spelling at apply time.
		if selection.GetNamespace() != "golden-images" || selected == "" ||
			fleetResourceString(selection, "spec", "family") != c.family ||
			fleetResourceString(selection, "spec", "mode") != "Block" {
			return nil, fmt.Errorf("%s must be a Block GoldenImageSelection for family %s in golden-images with a snapshotName", path, c.family)
		}
		if selected != reviewedName && selected != c.name {
			c.selectsOther = selected
			return body, nil
		}
		if selected != c.name {
			if err := unstructured.SetNestedField(selection.Object, c.name, "spec", "snapshotName"); err != nil {
				return nil, err
			}
			return marshalManagedObjects(selection.Object)
		}
		return body, nil
	}
	return nil, nil
}

func checkCatalogFluxCEL(path string) error {
	objects, err := readFleetObjects(path)
	if err != nil {
		return fmt.Errorf("Block golden catalog requires a reviewed Flux Kustomization v1 CRD with CEL at %s: %w", path, err)
	}
	for _, obj := range objects {
		if obj.GetKind() != "CustomResourceDefinition" || obj.GetName() != "kustomizations.kustomize.toolkit.fluxcd.io" {
			continue
		}
		versions, _, _ := unstructured.NestedSlice(obj.Object, "spec", "versions")
		for _, item := range versions {
			version, ok := item.(map[string]any)
			if !ok || version["name"] != "v1" || version["served"] != true {
				continue
			}
			if field, found, _ := unstructured.NestedMap(version, "schema", "openAPIV3Schema", "properties", "spec", "properties", "healthCheckExprs"); found && field["type"] == "array" {
				return nil
			}
		}
	}
	return fmt.Errorf("Block golden catalog requires Flux 2.5 or later with healthCheckExprs in the Kustomization v1 CRD at %s", path)
}

func checkCatalogBootstrapFlux(fleet, target string) error {
	gotk := filepath.Join(fleet, "clusters", target, "flux-system", "gotk-components.yaml")
	if _, err := os.Stat(gotk); !errors.Is(err, os.ErrNotExist) {
		return checkCatalogFluxCEL(gotk)
	}
	toolLock := filepath.Join(fleet, "scripts", "tool-versions.json")
	body, err := os.ReadFile(toolLock)
	if err != nil {
		return fmt.Errorf("Block golden catalog requires the Fleet starter's Flux tool pin: %w", err)
	}
	var lock struct {
		Tools map[string]struct {
			Version string `json:"version"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &lock); err != nil {
		return fmt.Errorf("read the Flux tool pin for Block goldens: %w", err)
	}
	if !catalogVersionAtLeast(lock.Tools["flux"].Version, "2.5.0") {
		return fmt.Errorf("Block golden catalog requires Flux 2.5 or later in the Fleet starter's tool pin")
	}
	return nil
}

func catalogVersionAtLeast(observed, required string) bool {
	actual, err := version.ParseSemantic(observed)
	return err == nil && !actual.LessThan(version.MustParseSemantic(required))
}

func checkCatalogRuntimeFlux(ctx context.Context, k8s ports.K8sClient) error {
	output, err := exec.CommandContext(ctx, "flux", "version", "--client").Output()
	if err != nil {
		return fmt.Errorf("verify the Flux CLI for Block goldens: %w", err)
	}
	fields := strings.Fields(string(output))
	if len(fields) == 0 || !catalogVersionAtLeast(fields[len(fields)-1], "2.5.0") {
		return fmt.Errorf("Block golden catalog requires the Flux CLI version 2.5 or later")
	}
	if k8s == nil {
		return nil
	}
	images, err := k8s.DeploymentImages(ctx, "flux-system")
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("verify the installed Flux controller for Block goldens: %w", err)
	}
	if image := images["kustomize-controller"]; image != "" {
		ref, _, _ := strings.Cut(image, "@")
		_, tag, tagged := strings.Cut(filepath.Base(ref), ":")
		if !tagged || !catalogVersionAtLeast(tag, "1.5.0") {
			return fmt.Errorf("Block golden catalog requires an installed Flux kustomize-controller version of 1.5 or later")
		}
	}
	return nil
}
