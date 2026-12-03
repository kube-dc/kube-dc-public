package clusterinit

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/version"
	"sigs.k8s.io/yaml"
)

const exposureListenerSetsMinimum = "v0.9.26"
const storageListenerSetRoutes = "platform/gateway-config/components/platform-listenerset/storage-routes"

const (
	managerTagKey    = "KUBE_DC_MANAGER_TAG"
	managerDigestKey = "KUBE_DC_MANAGER_DIGEST"
)

// The first M1 release is also used by existing Fleet repositories without
// starter release metadata. Its SSE-S3 hotfix has no linker version and
// cannot start behind the exposure fence.
var qualifiedListenerSetManagerDigests = map[string]string{
	"v0.9.27": "sha256:f2319632174e50b666552fdbe6ad27d50952185345ca96a062f9b5cb3b2185c4",
}

func checkExposureScaffold(fleetRepo, clusterDir, envPath, minManager string, releasePins map[string]string) error {
	env, err := config.LoadEnv(envPath)
	if err != nil {
		return err
	}
	if minManager != exposureListenerSetsMinimum || env.GetOr("EXPOSURE_LISTENER_PLACEMENT", "") != "listenerset" ||
		env.GetOr("EXPOSURE_MIN_MANAGER", "") != minManager {
		return fmt.Errorf("scaffold: exposure state differs from the reviewed ListenerSet plan")
	}
	// The chart version and manager image version are independent Fleet pins.
	// The platform set includes non-reserved names, so use the first release
	// with M1 as the minimum image version for a fresh scaffold.
	const managerMinimum = "v0.9.27"
	managerTag := env.GetOr(managerTagKey, "")
	qualifiedDigest := qualifiedListenerSetManagerDigests[managerTag]
	if qualifiedDigest == "" && !scaffoldReleaseAtLeast(managerTag, managerMinimum) {
		return fmt.Errorf("scaffold: ListenerSets require KUBE_DC_MANAGER_TAG %s or newer, found %q", managerMinimum, managerTag)
	}
	// A tag is only descriptive in an image reference with a digest.
	if digest := env.GetOr(managerDigestKey, ""); digest != "" && digest != qualifiedDigest &&
		(managerTag != releasePins[managerTagKey] || digest != releasePins[managerDigestKey]) {
		return fmt.Errorf("scaffold: KUBE_DC_MANAGER_DIGEST is not qualified for %s; use the matching release pin or select the manager by tag", managerTag)
	}
	const envoyMinimum = "v1.10.0"
	envoyTag := env.GetOr("ENVOY_GATEWAY_VERSION", envoyMinimum)
	if !scaffoldReleaseAtLeast(envoyTag, envoyMinimum) {
		return fmt.Errorf("scaffold: ListenerSets require Envoy Gateway %s or newer, found %q", envoyMinimum, envoyTag)
	}
	return checkExposureWiring(fleetRepo, clusterDir, minManager)
}

func scaffoldReleaseAtLeast(tag, minimum string) bool {
	v, err := version.ParseSemantic(tag)
	return err == nil && v.AtLeast(version.MustParseSemantic(minimum))
}

func platformListenerTarget(listenerSet bool) (kind, name string) {
	if listenerSet {
		return "ListenerSet", "platform"
	}
	return "Gateway", "eg"
}

type exposureRef struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

type exposureKustomization struct {
	Kind      string      `json:"kind"`
	Metadata  exposureRef `json:"metadata"`
	Resources []string    `json:"resources"`
	Spec      struct {
		Path       string        `json:"path"`
		Components []string      `json:"components"`
		Force      bool          `json:"force"`
		DependsOn  []exposureRef `json:"dependsOn"`
		PostBuild  struct {
			SubstituteFrom []exposureRef `json:"substituteFrom"`
		} `json:"postBuild"`
	} `json:"spec"`
}

// checkExposureWiring checks the starter's source graph. The version and
// placement settings alone also occur in existing installations whose state
// was applied to the live cluster and is absent from the Fleet overlay.
func checkExposureWiring(fleetRepo, clusterDir, minManager string) error {
	const setComponents = "gateway-config/components/platform-listenerset"
	var root, platform, edge, stateComponent exposureKustomization
	for _, entry := range []struct {
		name string
		doc  *exposureKustomization
	}{
		{"platform-edge.yaml", &edge},
		{"platform.yaml", &platform},
		{"kustomization.yaml", &root},
	} {
		if err := readExposureManifest(filepath.Join(clusterDir, entry.name), entry.doc); err != nil {
			return err
		}
	}
	if root.Kind != "Kustomization" || !hasExposurePath(root.Resources, "platform.yaml") || !hasExposurePath(root.Resources, "platform-edge.yaml") {
		return fmt.Errorf("scaffold: ListenerSet plan requires platform.yaml and platform-edge.yaml in the root kustomization resources")
	}
	if platform.Kind != "Kustomization" || platform.Metadata.Name != "platform" || platform.Metadata.Namespace != "flux-system" ||
		path.Clean(platform.Spec.Path) != "platform" ||
		!hasExposurePath(platform.Spec.Components, setComponents+"/starter-platform") ||
		!hasExposurePath(platform.Spec.Components, setComponents+"/routes") ||
		!hasExposurePath(platform.Spec.Components, "gateway-config/components/without-edge") {
		return fmt.Errorf("scaffold: platform.yaml must select the starter state, platform routes and without-edge components")
	}
	if edge.Kind != "Kustomization" || edge.Metadata.Name != "platform-edge" || edge.Metadata.Namespace != "flux-system" ||
		path.Clean(edge.Spec.Path) != "platform/gateway-config/edge" || edge.Spec.Force ||
		!hasExposurePath(edge.Spec.Components, "../components/platform-listenerset/edge") ||
		!hasExposurePath(edge.Spec.Components, "../components/platform-listenerset/starter-edge") {
		return fmt.Errorf("scaffold: platform-edge.yaml must own the Gateway and starter ListenerSet without forced replacement")
	}
	if !slices.ContainsFunc(platform.Spec.DependsOn, func(ref exposureRef) bool {
		return ref.Name == "platform-edge" && (ref.Namespace == "" || ref.Namespace == "flux-system")
	}) || !slices.ContainsFunc(platform.Spec.PostBuild.SubstituteFrom, func(ref exposureRef) bool {
		return ref.Kind == "ConfigMap" && ref.Name == "cluster-config"
	}) {
		return fmt.Errorf("scaffold: platform.yaml needs the platform-edge dependency and cluster-config substitution")
	}
	stateDir := filepath.Join(fleetRepo, "platform", setComponents, "starter-platform")
	if err := readExposureManifest(filepath.Join(stateDir, "kustomization.yaml"), &stateComponent); err != nil {
		return err
	}
	if stateComponent.Kind != "Component" || !hasExposurePath(stateComponent.Resources, "exposure-state.yaml") {
		return fmt.Errorf("scaffold: the starter-platform component must include exposure-state.yaml")
	}
	var state corev1.ConfigMap
	if err := readExposureManifest(filepath.Join(stateDir, "exposure-state.yaml"), &state); err != nil {
		return err
	}
	fence := state.Data["minManagerVersion"]
	if state.Kind != "ConfigMap" || state.Name != "kube-dc-exposure-state" || state.Namespace != "kube-dc" ||
		state.Data["listenerPlacement"] != "listenerset" || state.Data["claims"] != "authoritative" ||
		state.Data["setLayout"] != "packed" || (fence != minManager && fence != "${EXPOSURE_MIN_MANAGER}") {
		return fmt.Errorf("scaffold: the starter exposure ConfigMap must seed authoritative claims and packed ListenerSets with the reviewed manager fence")
	}
	return nil
}

func hasExposurePath(entries []string, name string) bool {
	return slices.ContainsFunc(entries, func(entry string) bool { return path.Clean(entry) == name })
}

func readExposureManifest(path string, target any) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("scaffold: read ListenerSet wiring: %w", err)
	}
	if err := yaml.Unmarshal(body, target); err != nil {
		return fmt.Errorf("scaffold: parse ListenerSet wiring in %s: %w", path, err)
	}
	return nil
}
