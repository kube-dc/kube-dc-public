package clusterinit

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"k8s.io/apimachinery/pkg/util/validation"
	yamlmarshal "sigs.k8s.io/yaml"
)

const (
	managedSSHImagesOverlay = "vm-ssh-managed-goldens"
	managedSSHImageBase     = "platform/" + managedSSHImagesOverlay
	managedSSHReleaseFile   = "managed-ssh-images.json"
	// managedSSHSelectedRelease is the ConfigMap the manager's Project image
	// catalog reads (kube-dc contract §14 D2): the release last prepared for
	// this target. It is the one overlay file that is rewritten.
	managedSSHSelectedRelease     = "selected-release.yaml"
	managedSSHSelectedReleaseName = "vm-ssh-managed-images"
	managedSSHNamespace           = "vm-ssh-image-candidates"
	managedSSHStorageClass        = "rbd-vm"
	managedSSHSnapshotClass       = "rbd-vm-golden"
	managedSSHDriver              = "rook-ceph.rbd.csi.ceph.com"
	fluxKustomizeAPI              = "kustomize.toolkit.fluxcd.io/v1"
	// maxManagedSSHRelease keeps the selected-release ConfigMap under the API
	// server's 1 MiB limit on its keys plus values; the manager uses the same bound.
	maxManagedSSHRelease = 1<<20 - len(managedSSHReleaseFile)
)

var (
	managedCloudUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	managedReleaseID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	managedDigest    = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	managedOCIRepo   = regexp.MustCompile(`^[a-z0-9.-]+(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-][a-z0-9]+)*)+$`)
)

type managedSSHImageOptions struct {
	existing bool
	required bool
	release  *managedSSHImageRelease
}

type managedSSHImageRelease struct {
	SchemaVersion int `json:"schemaVersion"`
	Placement     *struct {
		StorageClass  string `json:"storageClass"`
		SnapshotClass string `json:"snapshotClass"`
	} `json:"placement,omitempty"`
	Release      string            `json:"release"`
	Architecture string            `json:"architecture"`
	Images       []managedSSHImage `json:"images"`
	raw          []byte
}

type managedSSHImage struct {
	Family     string `json:"family"`
	CatalogOS  string `json:"catalogOS"`
	CloudUser  string `json:"cloudUser,omitempty"`
	Firmware   string `json:"firmware,omitempty"`
	Image      string `json:"image"`
	VolumeMode string `json:"volumeMode"`
	AccessMode string `json:"accessMode"`
	MinimumGiB int    `json:"minimumGiB"`
	BootTest   string `json:"bootTest"`
	Source     struct {
		HTTP struct {
			URL           string `json:"url"`
			Checksum      string `json:"checksum"`
			CertConfigMap string `json:"certConfigMap"`
			SecretRef     string `json:"secretRef"`
		} `json:"http"`
	} `json:"source"`
}

func (r *managedSSHImageRelease) digest() string {
	if r == nil {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(r.raw))
}

func (i managedSSHImage) name(profile preparedVMStorage) string {
	family := strings.ReplaceAll(i.Family, ".", "-")
	if len(family) > 18 {
		family = strings.TrimRight(family[:18], "-")
	}
	input := fmt.Sprintf("%s\n%s\n%s\n%d\n%s\n%s", i.Family, i.Image, i.Source.HTTP.Checksum, i.MinimumGiB, profile.class, profile.snapshot)
	digest := sha256.Sum256([]byte(input))
	return fmt.Sprintf("vmssh-%s-%x", family, digest[:12])
}

func (o *InitOptions) supportsPreparedVMStorage() bool {
	profile, err := preparedVMStorageFrom(o.Sets)
	return err == nil && (scaffoldsObjectStorage(o.RookMode) || profile.external) && !o.NoKubeVirt && !o.AllowNoKubevirtEligible
}

func (o *InitOptions) managedSSHImagesModeForHash() string {
	if o.ManagedSSHImages == "auto" {
		return ""
	}
	return o.ManagedSSHImages
}

func (o *InitOptions) prepareManagedSSHImages() error {
	if _, err := preparedVMStorageFrom(o.Sets); err != nil {
		return err
	}
	o.managedSSHStarterDigest = nil
	o.managedSSHImagesManifest = nil
	o.ManagedSSHImagesDigest = ""
	switch o.ManagedSSHImages {
	case "", "auto", "on", "off":
	default:
		return fmt.Errorf("--managed-ssh-images must be auto, on, or off")
	}
	explicitRelease := o.ManagedSSHImagesRelease != ""
	if o.ManagedSSHImages == "off" && explicitRelease {
		return fmt.Errorf("--managed-ssh-images-release cannot be combined with --managed-ssh-images=off")
	}
	if !o.supportsPreparedVMStorage() && (o.ManagedSSHImages == "on" || explicitRelease) {
		return fmt.Errorf("managed SSH images require Rook Ceph or a qualified prepared VM storage profile and KubeVirt-eligible nodes")
	}
	if explicitRelease {
		release, err := loadManagedSSHImageRelease(o.ManagedSSHImagesRelease)
		if err != nil {
			return err
		}
		o.managedSSHImagesManifest = release
		o.ManagedSSHImagesDigest = release.digest()
	}
	return nil
}

// Review the checkout only when apply will use this starter. A greenfield
// import (including replacement of a staged starter) is reviewed by OCI ref.
func (o *InitOptions) reviewStarterManagedSSHImages() error {
	spec := o.VMStorage().managedSSHImages
	if spec == nil || o.ManagedSSHImagesRelease != "" || o.Repo == "" {
		return nil
	}
	if o.FleetMode != FleetExistingFleet {
		if !StarterShapePresent(o.Repo) {
			return nil
		}
		if _, replacing := StarterChangeRequested(o.Repo, o.StarterRef); replacing {
			return nil
		}
	}
	if err := spec.resolveRelease(o.Repo); err != nil {
		return err
	}
	digest := spec.release.digest()
	o.managedSSHStarterDigest = &digest
	o.managedSSHImagesManifest = spec.release
	o.ManagedSSHImagesDigest = digest
	return nil
}

func loadManagedSSHImageRelease(path string) (*managedSSHImageRelease, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("managed SSH images: open release %s: %w", path, err)
	}
	if !info.Mode().IsRegular() || info.Size() > int64(maxManagedSSHRelease) {
		return nil, fmt.Errorf("managed SSH images: release must be a regular JSON file of at most %d bytes, so its ConfigMap stays under 1 MiB", maxManagedSSHRelease)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("managed SSH images: open release %s: %w", path, err)
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, int64(maxManagedSSHRelease)+1))
	if err != nil {
		return nil, fmt.Errorf("managed SSH images: read release: %w", err)
	}
	if len(body) > maxManagedSSHRelease {
		return nil, fmt.Errorf("managed SSH images: release exceeds %d bytes, so its ConfigMap would exceed 1 MiB", maxManagedSSHRelease)
	}
	// The selected ConfigMap must carry these exact bytes; YAML would replace
	// invalid UTF-8 and break the sha256 annotation.
	if !utf8.Valid(body) {
		return nil, fmt.Errorf("managed SSH images: release is not valid UTF-8")
	}
	var r managedSSHImageRelease
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("managed SSH images: parse release: %w", err)
	}
	if r.SchemaVersion != 1 || r.Architecture != "amd64" || !managedReleaseID.MatchString(r.Release) || len(r.Images) == 0 {
		return nil, fmt.Errorf("managed SSH images: expected a version 1 amd64 release with an identifier and images")
	}
	if p := r.Placement; p != nil && (len(validation.IsDNS1123Subdomain(p.StorageClass)) != 0 || len(validation.IsDNS1123Subdomain(p.SnapshotClass)) != 0) {
		return nil, fmt.Errorf("managed SSH images: placement requires a storageClass and snapshotClass")
	}
	seenOS := make(map[string]bool, len(r.Images))
	seenFamily := make(map[string]bool, len(r.Images))
	for _, image := range r.Images {
		catalogOS := image.CatalogOS
		validOS := catalogOS != "" && catalogOS == strings.TrimSpace(catalogOS) &&
			len(catalogOS) <= 128 && strings.IndexFunc(catalogOS, unicode.IsControl) < 0
		if !vmGoldenNameRegex.MatchString(image.Family) || !validOS || len(image.Family) > 63 ||
			seenFamily[image.Family] || seenOS[catalogOS] {
			return nil, fmt.Errorf("managed SSH images: expected unique valid family and catalog OS for %q", image.Family)
		}
		seenFamily[image.Family] = true
		seenOS[image.CatalogOS] = true
		if user := image.CloudUser; user != "" && (!managedCloudUser.MatchString(user) || user == "root" || strings.HasPrefix(user, "kdc-")) {
			return nil, fmt.Errorf("managed SSH image %s has an invalid cloudUser", image.Family)
		}
		if image.BootTest != "two-clone-kvm-passed" {
			return nil, fmt.Errorf("managed SSH image %s requires passing two-clone KVM boot qualification", image.Family)
		}
		if image.Firmware != "" && image.Firmware != "efi" {
			return nil, fmt.Errorf("managed SSH image %s has invalid boot firmware", image.Family)
		}
		repo, digest, ok := strings.Cut(image.Image, "@")
		if !ok || !managedOCIRepo.MatchString(repo) || !managedDigest.MatchString(digest) {
			return nil, fmt.Errorf("managed SSH image %s requires a digest-pinned OCI reference", image.Family)
		}
		source := image.Source.HTTP
		u, err := url.Parse(source.URL)
		sum := strings.TrimPrefix(source.Checksum, "sha256:")
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path == "" ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(source.URL, "#\r\n\t ") ||
			!managedDigest.MatchString(source.Checksum) || !strings.Contains(u.Path, "/sha256/"+sum+"/") {
			return nil, fmt.Errorf("managed SSH image %s requires an HTTPS source under /sha256/<checksum>/", image.Family)
		}
		for _, name := range []string{source.CertConfigMap, source.SecretRef} {
			if name != "" && len(validation.IsDNS1123Subdomain(name)) != 0 {
				return nil, fmt.Errorf("managed SSH image %s requires same-namespace DNS names for its CDI HTTP references", image.Family)
			}
		}
		if image.VolumeMode != "Block" || image.AccessMode != "ReadWriteMany" || image.MinimumGiB < 1 || image.MinimumGiB > 1024 {
			return nil, fmt.Errorf("managed SSH image %s requires Block, ReadWriteMany, and a minimumGiB between 1 and 1024", image.Family)
		}
	}
	r.raw = body
	return &r, nil
}

// ValidateManagedSSHImageRelease checks a published manifest and returns its digest.
func ValidateManagedSSHImageRelease(path string, publicStarter bool) (string, error) {
	release, err := loadManagedSSHImageRelease(path)
	if err != nil {
		return "", err
	}
	if publicStarter {
		if err := release.validatePublicStarter(); err != nil {
			return "", err
		}
	}
	return release.digest(), nil
}

func (r *managedSSHImageRelease) validatePublicStarter() error {
	for _, image := range r.Images {
		if image.Source.HTTP.SecretRef != "" || image.Source.HTTP.CertConfigMap != "" {
			return fmt.Errorf("managed SSH image %s has a site-specific CDI HTTP reference; public starters require public HTTPS sources", image.Family)
		}
	}
	return nil
}

func (spec *managedSSHImageOptions) resolveRelease(fleetRepo string) error {
	if spec.release != nil {
		return nil
	}
	path := filepath.Join(fleetRepo, managedSSHImageBase, managedSSHReleaseFile)
	release, err := loadManagedSSHImageRelease(path)
	// Without a starter release the installation builds its own images
	// (site mode, managedsshsite.go) when the starter carries the component.
	if errors.Is(err, os.ErrNotExist) && (!spec.required || starterHasManagedSSHSite(fleetRepo)) {
		return nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("managed SSH images: this Fleet starter has neither a release nor %s; supply a qualified managed-ssh-images.json", managedSSHSiteComponent)
	}
	if err != nil {
		return err
	}
	if err := release.validatePublicStarter(); err != nil {
		return err
	}
	spec.release = release
	return nil
}

// PrepareManagedSSHImages adds a qualified release to an existing Fleet target.
func PrepareManagedSSHImages(fleetRepo, target, releasePath string, out io.Writer) error {
	if err := ValidateClusterNameField(target); err != nil {
		return err
	}
	if err := refuseManagedLinks(fleetRepo, target); err != nil {
		return err
	}
	if site, err := managedSSHSiteSelected(fleetRepo, target); err != nil {
		return err
	} else if site {
		return fmt.Errorf("managed SSH images: clusters/%s builds its own images (%s); a Fleet-selected release would take the selection from that job", target, managedSSHSiteFile)
	}
	opts := managedSSHImageOptions{required: true, existing: true}
	if releasePath != "" {
		r, err := loadManagedSSHImageRelease(releasePath)
		if err != nil {
			return err
		}
		opts.release = r
	}
	return writeManagedSSHImages(fleetRepo, target, opts, out)
}

func writeManagedSSHImages(fleetRepo, target string, opts managedSSHImageOptions, out io.Writer) error {
	if err := ValidateClusterNameField(target); err != nil {
		return fmt.Errorf("managed SSH images: invalid Fleet target: %w", err)
	}
	if err := opts.resolveRelease(fleetRepo); err != nil || opts.release == nil {
		return err
	}
	clusterDir := filepath.Join(fleetRepo, "clusters", target)
	clusterIndex := filepath.Join(clusterDir, "kustomization.yaml")
	releaseLock, err := lockFile(sopsLockPath(clusterIndex))
	if err != nil {
		return err
	}
	defer releaseLock()
	base := filepath.Join(fleetRepo, managedSSHImageBase, "kustomization.yaml")
	if _, err := os.Stat(base); err != nil {
		return fmt.Errorf("managed SSH images: the Fleet checkout needs %s: %w", managedSSHImageBase, err)
	}
	profile, err := targetPreparedVMStorage(fleetRepo, target)
	if err != nil {
		return err
	}
	if p := opts.release.Placement; p != nil && (p.StorageClass != profile.class || p.SnapshotClass != profile.snapshot) {
		return fmt.Errorf("managed SSH images: release placement %s/%s differs from target %s/%s", p.StorageClass, p.SnapshotClass, profile.class, profile.snapshot)
	}
	if profile.external && opts.existing {
		if err := checkCatalogFluxCEL(filepath.Join(clusterDir, "flux-system", "gotk-components.yaml")); err != nil {
			return err
		}
	}
	layers, err := readVMStorageFluxLayers(clusterDir, profile.dependency)
	if err != nil {
		return err
	}
	overlay := filepath.Join(clusterDir, managedSSHImagesOverlay)
	relativeBase, err := filepath.Rel(overlay, filepath.Dir(base))
	if err != nil {
		return err
	}
	resources := []string{filepath.ToSlash(relativeBase)}
	files := map[string][]byte{
		filepath.Join("releases", opts.release.Release+".json"): opts.release.raw,
	}
	layer, layerBody, err := profile.storageLayer(fleetRepo, layers)
	if err != nil {
		return err
	}
	if layer != "" {
		resources = append(resources, layer)
		files[layer] = layerBody
	}
	for _, image := range opts.release.Images {
		candidate := image.name(profile)
		filename := "rollout-" + candidate + ".yaml"
		resources = append(resources, filename)
		importPath, snapshotPath := filepath.Join(candidate, "import"), filepath.Join(candidate, "snapshot")
		fluxPath := "./clusters/" + target + "/" + managedSSHImagesOverlay + "/" + candidate
		if err := renderManagedSSHImage(files, image, filename, importPath, snapshotPath, fluxPath, profile); err != nil {
			return err
		}
	}
	if err := writeImmutableVMOverlay(overlay, files, resources); err != nil {
		return err
	}
	if err := writeSelectedManagedSSHRelease(overlay, opts.release); err != nil {
		return err
	}
	if err := patchVMOverlayResources(clusterIndex, []string{managedSSHImagesOverlay}); err != nil {
		return err
	}
	if out != nil {
		fmt.Fprintf(out, "Prepared managed SSH images for %s from release %s (%s).\n", target, opts.release.Release, opts.release.digest())
		fmt.Fprintf(out, "Selected release %s for the Project image catalog (ConfigMap %s/%s).\n", opts.release.Release, managedSSHNamespace, managedSSHSelectedReleaseName)
		for _, image := range opts.release.Images {
			fmt.Fprintf(out, "%s: DataVolume and VolumeSnapshot %s/%s, %s/%s, %d GiB minimum.\n",
				image.CatalogOS, managedSSHNamespace, image.name(profile), profile.class, profile.snapshot, image.MinimumGiB)
		}
	}
	return nil
}

func writeImmutableVMOverlay(overlay string, files map[string][]byte, resources []string) error {
	// Check existing identities before creating files, so a release ID or
	// candidate reused with different inputs cannot replace a live source.
	paths := make([]string, 0, len(files))
	for rel, desired := range files {
		path := filepath.Join(overlay, rel)
		body, err := os.ReadFile(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			paths = append(paths, rel)
		case err != nil:
			return err
		case !bytes.Equal(body, desired):
			return fmt.Errorf("VM storage: %s already has different content", path)
		}
	}
	sort.Strings(paths)
	for _, rel := range paths {
		path := filepath.Join(overlay, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := atomicWrite(path, files[rel], 0o644); err != nil {
			return err
		}
	}
	index := filepath.Join(overlay, "kustomization.yaml")
	if _, err := os.Stat(index); errors.Is(err, os.ErrNotExist) {
		data, err := marshalManagedObjects(managedResourceList(resources))
		if err != nil {
			return err
		}
		return atomicWrite(index, data, 0o644)
	} else if err != nil {
		return err
	}
	return patchVMOverlayResources(index, resources)
}

func patchVMOverlayResources(path string, resources []string) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(body), "\n")
	anyChanged := false
	for _, resource := range resources {
		patched, changed, err := patchKustomizationResource(resource)(lines)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		lines, anyChanged = patched, anyChanged || changed
	}
	if anyChanged {
		return atomicWrite(path, []byte(strings.Join(lines, "\n")), 0o644)
	}
	return nil
}

type managedObject = map[string]any

func managedResourceList(resources []string) managedObject {
	return managedObject{"apiVersion": "kustomize.config.k8s.io/v1beta1", "kind": "Kustomization", "resources": resources}
}

func managedResource(api, kind, name, namespace string) managedObject {
	metadata := managedObject{"name": name}
	if namespace != "" {
		metadata["namespace"] = namespace
	}
	return managedObject{"apiVersion": api, "kind": kind, "metadata": metadata}
}

func managedFluxLayer(name, path string, dependencies []string) managedObject {
	obj := managedResource(fluxKustomizeAPI, "Kustomization", name, "flux-system")
	dependsOn := make([]managedObject, 0, len(dependencies))
	for _, dependency := range dependencies {
		dependsOn = append(dependsOn, managedObject{"name": dependency})
	}
	obj["spec"] = managedObject{
		"sourceRef": managedObject{"kind": "GitRepository", "name": "flux-system"},
		"path":      path, "dependsOn": dependsOn, "prune": false, "deletionPolicy": "Orphan",
		"interval": "10m", "retryInterval": "2m", "timeout": "45m",
	}
	return obj
}

func marshalManagedObjects(objects ...managedObject) ([]byte, error) {
	var out bytes.Buffer
	for i, object := range objects {
		if i > 0 {
			out.WriteString("---\n")
		}
		body, err := yamlmarshal.Marshal(object)
		if err != nil {
			return nil, err
		}
		out.Write(body)
	}
	return out.Bytes(), nil
}

// writeSelectedManagedSSHRelease selects the release for the manager: the
// ConfigMap vm-ssh-managed-images in the candidate namespace holds the exact
// release file. Older releases keep their imports; only the selection moves.
func writeSelectedManagedSSHRelease(overlay string, release *managedSSHImageRelease) error {
	configMap := managedResource("v1", "ConfigMap", managedSSHSelectedReleaseName, managedSSHNamespace)
	configMap["metadata"].(managedObject)["annotations"] = managedObject{
		"security.kube-dc.com/vm-ssh-release":        release.Release,
		"security.kube-dc.com/vm-ssh-release-sha256": strings.TrimPrefix(release.digest(), "sha256:"),
	}
	configMap["data"] = managedObject{managedSSHReleaseFile: string(release.raw)}
	body, err := marshalManagedObjects(configMap)
	if err != nil {
		return err
	}
	if err := atomicWrite(filepath.Join(overlay, managedSSHSelectedRelease), body, 0o644); err != nil {
		return err
	}
	return patchVMOverlayResources(filepath.Join(overlay, "kustomization.yaml"), []string{managedSSHSelectedRelease})
}
