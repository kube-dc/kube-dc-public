package clusterinit

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
	"sigs.k8s.io/yaml"
)

func TestExposureScaffold(t *testing.T) {
	const state = "EXPOSURE_LISTENER_PLACEMENT=listenerset\nEXPOSURE_MIN_MANAGER=v0.9.26\n"
	const pins = "KUBE_DC_VERSION=v0.9.28\nKUBE_DC_MANAGER_TAG=v0.9.28\nENVOY_GATEWAY_VERSION=v1.10.0\n"
	const pinned = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	const different = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	releasePins := map[string]string{managerTagKey: "v0.9.28", managerDigestKey: pinned}
	for _, tc := range []struct {
		name, config, wantError string
		edge                    bool
	}{
		{name: "new installation", config: state + pins, edge: true},
		{name: "legacy scaffold", config: pins, edge: true, wantError: "differs from the reviewed"},
		{name: "missing edge", config: state + pins, wantError: "platform-edge"},
		{name: "older manager tag overrides chart", config: state + "KUBE_DC_VERSION=v0.9.28\nKUBE_DC_MANAGER_TAG=v0.9.25\n", edge: true, wantError: "KUBE_DC_MANAGER_TAG v0.9.27"},
		{name: "older Envoy", config: state + "KUBE_DC_MANAGER_TAG=v0.9.28\nENVOY_GATEWAY_VERSION=v1.9.3\n", edge: true, wantError: "Envoy Gateway v1.10.0"},
		{name: "manager image pin missing", config: state + "KUBE_DC_VERSION=v0.9.28\n", edge: true, wantError: "KUBE_DC_MANAGER_TAG v0.9.27"},
		{name: "Envoy prerelease", config: state + "KUBE_DC_MANAGER_TAG=v0.9.28\nENVOY_GATEWAY_VERSION=v1.10.0-rc.1\n", edge: true, wantError: "Envoy Gateway v1.10.0"},
		{name: "active digest matches starter", config: state + pins + "KUBE_DC_MANAGER_DIGEST=" + pinned + "\n", edge: true},
		{name: "digest-only override is unqualified", config: state + pins + "KUBE_DC_MANAGER_DIGEST=" + different + "\n", edge: true, wantError: "DIGEST is not qualified"},
		{name: "another manager tag cannot borrow the release digest", config: state + "KUBE_DC_MANAGER_TAG=v0.9.29\nKUBE_DC_MANAGER_DIGEST=" + pinned + "\n", edge: true, wantError: "DIGEST is not qualified"},
		{name: "qualified Fleet release", config: state + "KUBE_DC_MANAGER_TAG=v0.9.27\nKUBE_DC_MANAGER_DIGEST=" + qualifiedListenerSetManagerDigests["v0.9.27"] + "\n", edge: true},
		{name: "unversioned Fleet hotfix", config: state + "KUBE_DC_MANAGER_TAG=v0.9.27-sse-claim.1\nKUBE_DC_MANAGER_DIGEST=sha256:9b9322fa957d6239d9ec55730ced49297543e054b4cd438c26354056e721b15d\n", edge: true, wantError: "KUBE_DC_MANAGER_TAG v0.9.27"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "cluster-config.env")
			if err := os.WriteFile(path, []byte(tc.config), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.edge {
				writeExposureScaffoldFixture(t, dir, dir)
			}
			err := checkExposureScaffold(dir, dir, path, exposureListenerSetsMinimum, releasePins)
			if tc.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("got %v, want an error containing %q", err, tc.wantError)
			}
		})
	}
}

func writeExposureScaffoldFixture(t *testing.T, repo, overlay string) {
	t.Helper()
	stateDir := filepath.Join(repo, "platform", "gateway-config", "components", "platform-listenerset", "starter-platform")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		filepath.Join(overlay, "kustomization.yaml"): `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - flux-system
  - secrets.enc.yaml
  - platform.yaml
  - platform-edge.yaml
`,
		filepath.Join(overlay, "platform.yaml"): `apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  namespace: flux-system
  name: platform
spec:
  path: ./platform
  dependsOn:
    - name: platform-edge
  postBuild:
    substituteFrom:
      - kind: ConfigMap
        name: cluster-config
  components:
    - ./gateway-config/components/platform-listenerset/starter-platform
    - ./gateway-config/components/platform-listenerset/routes
    - ./gateway-config/components/without-edge
`,
		filepath.Join(overlay, "platform-edge.yaml"): `apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  namespace: flux-system
  name: platform-edge
spec:
  path: ./platform/gateway-config/edge
  components:
    - ../components/platform-listenerset/edge
    - ../components/platform-listenerset/starter-edge
`,
		filepath.Join(stateDir, "kustomization.yaml"): `apiVersion: kustomize.config.k8s.io/v1alpha1
kind: Component
resources:
  - exposure-state.yaml
`,
		filepath.Join(stateDir, "exposure-state.yaml"): `apiVersion: v1
kind: ConfigMap
metadata:
  namespace: kube-dc
  name: kube-dc-exposure-state
data:
  claims: authoritative
  listenerPlacement: listenerset
  setLayout: packed
  minManagerVersion: "${EXPOSURE_MIN_MANAGER}"
`,
	} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExposureScaffoldDoesNotRegenerateResumeOverlay(t *testing.T) {
	repo := t.TempDir()
	marker := filepath.Join(repo, "clusters", "resume", "cluster-config.env")
	runner := &fakeScriptRunner{}
	err := Scaffold(context.Background(), ScaffoldOptions{
		FleetRepo:      repo,
		Plan:           &Plan{ClusterName: "resume", Mode: ModeResume},
		NodeExternalIP: "203.0.113.10",
		Runner:         runner,
	})
	if err == nil || !strings.Contains(err.Error(), "resume requires the existing cluster overlay") {
		t.Fatalf("got %v, want refusal before scaffolding a resume", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("resume wrote the overlay: %v", err)
	}
}

func TestExposureScaffoldPassesReviewedPlacementToFleet(t *testing.T) {
	repo := t.TempDir()
	bootstrap := filepath.Join(repo, "bootstrap")
	if err := os.Mkdir(bootstrap, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bootstrap, "add-cluster.sh"), []byte("# scaffold-capability: gateway-listener-sets-v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode      Mode
		minimum   string
		placement string
	}{
		{ModeInstall, exposureListenerSetsMinimum, "listenerset"},
		{ModeAdopt, "", "gateway"},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			runner := &fakeScriptRunner{lines: []ports.Line{{Stream: ports.StreamExit, Text: "1"}}}
			err := Scaffold(context.Background(), ScaffoldOptions{
				FleetRepo:      repo,
				Plan:           &Plan{ClusterName: "example", Mode: tc.mode, ExposureMinManager: tc.minimum},
				NodeExternalIP: "203.0.113.10",
				Runner:         runner,
			})
			if !errors.Is(err, ErrScaffoldScriptFailed) || len(runner.calls) != 1 || runner.calls[0].Kind != ports.ScriptAddCluster {
				t.Fatalf("expected scaffold to invoke add-cluster.sh once, got %v", err)
			}
			if got := runner.calls[0].Env["SCAFFOLD_EXPOSURE_LISTENER_PLACEMENT"]; got != tc.placement {
				t.Fatalf("add-cluster.sh received placement %q, want %q", got, tc.placement)
			}
		})
	}
}

func TestExposureScaffoldWiresGatewayPatchesToEdge(t *testing.T) {
	dir := t.TempDir()
	const seed = "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata:\n  name: platform\nspec:\n  path: ./platform\n"
	for _, name := range []string{"platform.yaml", "platform-edge.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(seed), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const env = "METALLB_FLOATING_IP=198.51.100.2\nNODE_EXTERNAL_IP=203.0.113.10\nS3_HOSTNAME=s3.example.test\n"
	for range 2 {
		if err := writeGatewayVIPPatch(dir, env, io.Discard); err != nil {
			t.Fatal(err)
		}
		if err := writeS3ListenerPatch(dir, env, false, io.Discard); err != nil {
			t.Fatal(err)
		}
		if err := ensureRegistryDepotListener(dir, false, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(t, dir, "platform.yaml"); got != seed {
		t.Errorf("the non-owner platform file changed:\n%s", got)
	}
	edge := read(t, dir, "platform-edge.yaml")
	for _, marker := range []string{gatewayVIPMarker, gatewayServiceVIPMarker, s3ListenerMarker, registryListenerMarker} {
		if n := strings.Count(edge, marker); n != 1 {
			t.Errorf("patch %q appears %d times in platform-edge.yaml, want 1", marker, n)
		}
	}
}

func TestExposureScaffoldWiresOptionalStorageToPlatformListenerSet(t *testing.T) {
	const cluster = "region/zone"
	repo := seedScaffold(t, cluster)
	overlay := filepath.Join(repo, "clusters", cluster)
	writeExposureScaffoldFixture(t, repo, overlay)
	if err := patchFileLines(filepath.Join(overlay, "kustomization.yaml"), patchKustomizationResource("infrastructure.yaml")); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(repo, "platform", "registry-depot")
	if err := os.MkdirAll(registry, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(registry, "secret.enc.yaml"), []byte("stringData:\n  htpasswd: ENC[AES256_GCM,data:x]\nsops:\n  age: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	storage := ObjectStorageSpec{Mode: RookCephLocal, S3Hostname: "objects.example.test", platformListenerSet: true}
	accelerators := ImageAccelSpec{Enabled: true, S3: true, platformListenerSet: true}
	for range 2 {
		if err := WriteObjectStorage(repo, cluster, "example.test", storage, nil); err != nil {
			t.Fatal(err)
		}
		if err := WriteImageAccel(repo, cluster, accelerators, nil); err != nil {
			t.Fatal(err)
		}
	}
	edge := read(t, overlay, "platform-edge.yaml")
	var layer struct {
		Spec struct {
			Patches []struct {
				Target exposureRef `json:"target"`
				Patch  string      `json:"patch"`
			} `json:"patches"`
		} `json:"spec"`
	}
	if err := yaml.Unmarshal([]byte(edge), &layer); err != nil {
		t.Fatal(err)
	}
	if len(layer.Spec.Patches) != 2 {
		t.Fatalf("expected one S3 and one registry listener patch, got %d", len(layer.Spec.Patches))
	}
	for _, patch := range layer.Spec.Patches {
		if patch.Target != (exposureRef{Kind: "ListenerSet", Name: "platform", Namespace: "envoy-gateway-system"}) {
			t.Errorf("unexpected listener target: %+v", patch.Target)
		}
	}
	for _, needle := range []string{"name: https-s3", "hostname: \"objects.example.test\"", "name: s3-server-tls", "name: https-registry", "name: registry-server-tls"} {
		if !strings.Contains(edge, needle) {
			t.Errorf("edge is missing %q", needle)
		}
	}
	storageOverlay := read(t, overlay, "object-storage/kustomization.yaml")
	if !strings.Contains(storageOverlay, "components:\n  - ../../../../"+storageListenerSetRoutes+"\n") {
		t.Fatal("the nested object-storage overlay lacks its ListenerSet route component")
	}
	registryLayer := read(t, overlay, "registry-depot.yaml")
	if got := layerComponents(registryLayer); len(got) != 1 || got[0] != "../gateway-config/components/platform-listenerset/storage-routes" {
		t.Fatalf("unexpected registry route component: %v", got)
	}
	internalOnly := objectStorageOverlayYAML(cluster, ObjectStorageSpec{
		Mode: RookCephLocal, NoS3Exposure: true, platformListenerSet: true,
	})
	if strings.Contains(internalOnly, storageListenerSetRoutes) {
		t.Fatal("internal-only S3 does not use a public ListenerSet route component")
	}
}

func TestLoadPlanRefusesUnreviewedInstallExposure(t *testing.T) {
	plan := &Plan{Version: PlanSchemaVersion, Mode: ModeInstall, InstallationKind: "kube-dc"}
	var err error
	plan.PlanHash, err = plan.computeHash()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "saved-plan.json")
	if err := WritePlanFile(plan, path); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPlan(path); !errors.Is(err, ErrPlanSchemaVersion) {
		t.Fatalf("replayed a previously valid install plan without reviewed exposure state: %v", err)
	}
}
