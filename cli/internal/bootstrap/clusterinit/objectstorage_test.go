package clusterinit

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// --- fixtures: the add-cluster.sh-generated shapes the patchers target ---

const genPlatformYAML = `apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: platform
  namespace: flux-system
spec:
  dependsOn:
    - name: infra-core
  interval: 10m
  retryInterval: 2m
  timeout: 15m
  path: ./platform
  prune: false
  force: true
`

const genKustomizationYAML = `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - infrastructure.yaml
  - platform.yaml
  - secrets.enc.yaml
configMapGenerator:
  - name: cluster-config
    namespace: flux-system
    envs:
      - cluster-config.env
generatorOptions:
  disableNameSuffixHash: true
`

func localSpec() ObjectStorageSpec {
	return ObjectStorageSpec{
		Mode:      RookCephLocal,
		OSDNode:   "host6-a",
		OSDSizeGB: 500,
	}
}

// --- overlay rendering ---

func TestObjectStorageOverlay_FlatName(t *testing.T) {
	body := objectStorageOverlayYAML("east1", localSpec())
	for _, want := range []string{
		"- ../../../infrastructure/object-storage/modes/rook-ceph-local",
		"- ../../../infrastructure/object-storage/bucket-provisioning",
		"- ../../../infrastructure/object-storage/exposure",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("overlay missing %q\nFULL:\n%s", want, body)
		}
	}
	if strings.Contains(body, "../../../../") {
		t.Errorf("flat name must use exactly 3 ups\nFULL:\n%s", body)
	}
}

func TestObjectStorageOverlay_NestedNameDepth(t *testing.T) {
	// clusters/eu/dc1/object-storage is one level deeper — the live
	// nested siblings use 4 ups.
	body := objectStorageOverlayYAML("eu/dc1", localSpec())
	if !strings.Contains(body, "- ../../../../infrastructure/object-storage/modes/rook-ceph-local") {
		t.Errorf("nested name must use 4 ups\nFULL:\n%s", body)
	}
}

func TestObjectStorageOverlay_NoExposure(t *testing.T) {
	spec := localSpec()
	spec.NoS3Exposure = true
	body := objectStorageOverlayYAML("east1", spec)
	if strings.Contains(body, "exposure") && strings.Contains(body, "- ../../../infrastructure/object-storage/exposure") {
		t.Errorf("--no-s3-exposure must omit the exposure resource\nFULL:\n%s", body)
	}
	if !strings.Contains(body, "bucket-provisioning") {
		t.Errorf("bucket-provisioning must stay (Mimir/Loki OBCs)\nFULL:\n%s", body)
	}
}

// --- Flux layer rendering ---

func TestInfraObjectStorageYAML_Shape(t *testing.T) {
	body := infraObjectStorageYAML("eu/dc1", ObjectStorageSpec{Mode: RookCephPVC})
	for _, want := range []string{
		"name: infra-object-storage",
		"- name: infra-storage-prerequisites",
		"path: ./clusters/eu/dc1/object-storage",
		"prune: false",
		"force: true",
		"kind: CephCluster",
		"name: rook-ceph",
		"namespace: rook-ceph",
		"name: sops-age",
		"name: cluster-config",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("Flux layer missing %q\nFULL:\n%s", want, body)
		}
	}
	// The CephObjectStore anti-pattern must never sneak in as a
	// healthCheck (no Ready condition — hangs the Kustomization).
	if strings.Contains(body, "kind: CephObjectStore") {
		t.Errorf("CephObjectStore must not be a healthCheck\nFULL:\n%s", body)
	}
}

// --- patchers ---

func TestPatchPlatformDependsOn_GeneratedShape(t *testing.T) {
	lines := strings.Split(genPlatformYAML, "\n")
	out, changed, err := patchPlatformDependsOn(lines)
	if err != nil || !changed {
		t.Fatalf("patch: changed=%v err=%v", changed, err)
	}
	body := strings.Join(out, "\n")
	want := "  dependsOn:\n    - name: infra-core\n    - name: infra-object-storage\n  interval: 10m"
	if !strings.Contains(body, want) {
		t.Errorf("dependsOn insertion wrong:\n%s", body)
	}
}

func TestPatchPlatformDependsOn_Idempotent(t *testing.T) {
	lines := strings.Split(genPlatformYAML, "\n")
	once, _, _ := patchPlatformDependsOn(lines)
	twice, changed, err := patchPlatformDependsOn(once)
	if err != nil {
		t.Fatalf("second patch: %v", err)
	}
	if changed {
		t.Error("second patch must be a no-op")
	}
	if strings.Count(strings.Join(twice, "\n"), "infra-object-storage") != 1 {
		t.Errorf("duplicate insertion:\n%s", strings.Join(twice, "\n"))
	}
}

func TestPatchPlatformDependsOn_MissingBlockErrors(t *testing.T) {
	lines := []string{"spec:", "  interval: 10m"}
	if _, _, err := patchPlatformDependsOn(lines); err == nil {
		t.Fatal("missing dependsOn must error (silent skip = platform races the OBC provisioner)")
	}
}

func TestPatchPlatformDependsOn_CommentDoesNotFalsePositive(t *testing.T) {
	// Reviewer P3 2026-07-04: a COMMENT mentioning the layer must not
	// trip the idempotence check — the actual dependsOn entry is what
	// matters. Silent skip here would ship the platform/OBC race.
	commented := "# platform waits for infra-object-storage (see PRD)\n" + genPlatformYAML
	out, changed, err := patchPlatformDependsOn(strings.Split(commented, "\n"))
	if err != nil || !changed {
		t.Fatalf("comment must not suppress patching: changed=%v err=%v", changed, err)
	}
	if !strings.Contains(strings.Join(out, "\n"), "    - name: infra-object-storage") {
		t.Errorf("entry not inserted despite comment:\n%s", strings.Join(out, "\n"))
	}
}

func TestPatchKustomizationResources_CommentDoesNotFalsePositive(t *testing.T) {
	commented := "# resources include infra-object-storage.yaml eventually\n" + genKustomizationYAML
	out, changed, err := patchKustomizationResources(strings.Split(commented, "\n"))
	if err != nil || !changed {
		t.Fatalf("comment must not suppress patching: changed=%v err=%v", changed, err)
	}
	if !strings.Contains(strings.Join(out, "\n"), "  - infra-object-storage.yaml") {
		t.Errorf("entry not inserted despite comment:\n%s", strings.Join(out, "\n"))
	}
}

func TestPatchKustomizationResources_GeneratedShape(t *testing.T) {
	lines := strings.Split(genKustomizationYAML, "\n")
	out, changed, err := patchKustomizationResources(lines)
	if err != nil || !changed {
		t.Fatalf("patch: changed=%v err=%v", changed, err)
	}
	body := strings.Join(out, "\n")
	want := "  - infrastructure.yaml\n  - infra-storage-prerequisites.yaml\n  - infra-object-storage.yaml\n  - platform.yaml"
	if !strings.Contains(body, want) {
		t.Errorf("resources insertion wrong:\n%s", body)
	}
}

func TestPatchKustomizationResources_IdempotentAndMissing(t *testing.T) {
	once, _, _ := patchKustomizationResources(strings.Split(genKustomizationYAML, "\n"))
	_, changed, err := patchKustomizationResources(once)
	if err != nil || changed {
		t.Fatalf("second patch must no-op cleanly: changed=%v err=%v", changed, err)
	}
	if _, _, err := patchKustomizationResources([]string{"resources:", "  - platform.yaml"}); err == nil {
		t.Fatal("missing infrastructure.yaml entry must error")
	}
}

// --- env keys ---

func TestObjectStorageEnvKeys_PerMode(t *testing.T) {
	cases := []struct {
		name string
		spec ObjectStorageSpec
		want []string // "KEY=VALUE" expectations, in order
	}{
		{
			"local with device",
			ObjectStorageSpec{Mode: RookCephLocal, OSDNode: "host6-a", OSDSizeGB: 500, OSDDevice: "sdb"},
			[]string{"OBJECT_STORAGE_MODE=rook-ceph-local", "S3_HOSTNAME=s3.east1.example.com", "CEPH_LOCAL_OSD_NODE=host6-a", "CEPH_LOCAL_OSD_SIZE_GB=500", "CEPH_LOCAL_OSD_DEVICE=sdb", "CEPH_REPLICATION_SIZE=1"},
		},
		{
			"local default device omitted",
			ObjectStorageSpec{Mode: RookCephLocal, OSDNode: "host6-a", OSDSizeGB: 500},
			[]string{"OBJECT_STORAGE_MODE=rook-ceph-local", "S3_HOSTNAME=s3.east1.example.com", "CEPH_LOCAL_OSD_NODE=host6-a", "CEPH_LOCAL_OSD_SIZE_GB=500", "CEPH_REPLICATION_SIZE=1"},
		},
		{
			"multi-node sorted slots",
			ObjectStorageSpec{Mode: RookCephMultiNode, CephNodes: map[string]string{
				"host7-a": "sdc", "host5-a": "sdb", "host6-a": "sdb",
			}},
			[]string{
				"OBJECT_STORAGE_MODE=rook-ceph-multi-node",
				"S3_HOSTNAME=s3.east1.example.com",
				"CEPH_REPLICATION_SIZE=2",
				"CEPH_NODE_1=host5-a", "CEPH_NODE_1_DEVICE=sdb",
				"CEPH_NODE_2=host6-a", "CEPH_NODE_2_DEVICE=sdb",
				"CEPH_NODE_3=host7-a", "CEPH_NODE_3_DEVICE=sdc",
			},
		},
		{
			"pvc with defaults elided",
			ObjectStorageSpec{Mode: RookCephPVC, StorageClass: "fast-ssd"},
			[]string{"OBJECT_STORAGE_MODE=rook-ceph-pvc", "S3_HOSTNAME=s3.east1.example.com", "CEPH_OSD_STORAGE_CLASS=fast-ssd"},
		},
		{
			"pvc explicit counts",
			ObjectStorageSpec{Mode: RookCephPVC, StorageClass: "fast-ssd", OSDCount: 3, OSDVolumeSizeGB: 400},
			[]string{"OBJECT_STORAGE_MODE=rook-ceph-pvc", "S3_HOSTNAME=s3.east1.example.com", "CEPH_OSD_STORAGE_CLASS=fast-ssd", "CEPH_OSD_COUNT=3", "CEPH_OSD_VOLUME_SIZE_GB=400"},
		},
		{
			"explicit s3 hostname wins",
			ObjectStorageSpec{Mode: RookCephPVC, StorageClass: "fast-ssd", S3Hostname: "objects.example.net"},
			[]string{"OBJECT_STORAGE_MODE=rook-ceph-pvc", "S3_HOSTNAME=objects.example.net", "CEPH_OSD_STORAGE_CLASS=fast-ssd"},
		},
		{
			// OS-4: disabled carries exactly the suspend gate — no
			// S3_HOSTNAME (there is no S3 endpoint to name).
			"disabled → suspend key only",
			ObjectStorageSpec{Mode: RookDisabled},
			[]string{"OBJECT_STORAGE_DISABLED=true"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			kv := objectStorageEnvKeys("east1.example.com", tc.spec)
			var got []string
			for _, p := range kv {
				got = append(got, p[0]+"="+p[1])
			}
			if strings.Join(got, ";") != strings.Join(tc.want, ";") {
				t.Errorf("env keys mismatch\n got: %v\nwant: %v", got, tc.want)
			}
		})
	}
}

// --- end-to-end writer ---

// seedScaffold builds a temp fleet with the add-cluster.sh-generated
// file shapes the writer patches.
func seedScaffold(t *testing.T, clusterName string) string {
	t.Helper()
	repo := t.TempDir()
	dir := filepath.Join(repo, "clusters", clusterName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("platform.yaml", genPlatformYAML)
	write("kustomization.yaml", genKustomizationYAML)
	write("cluster-config.env", "CLUSTER_NAME="+clusterName+"\nDOMAIN=east1.example.com\n")
	return repo
}

func TestWriteObjectStorage_EndToEnd(t *testing.T) {
	repo := seedScaffold(t, "east1")
	spec := ObjectStorageSpec{Mode: RookCephMultiNode, CephNodes: map[string]string{
		"host5-a": "sdb", "host6-a": "sdb", "host7-a": "sdc",
	}}
	if err := WriteObjectStorage(repo, "east1", "east1.example.com", spec, nil); err != nil {
		t.Fatalf("WriteObjectStorage: %v", err)
	}
	dir := filepath.Join(repo, "clusters", "east1")

	overlay, err := os.ReadFile(filepath.Join(dir, "object-storage", "kustomization.yaml"))
	if err != nil {
		t.Fatalf("overlay not written: %v", err)
	}
	if !strings.Contains(string(overlay), "modes/rook-ceph-multi-node") {
		t.Errorf("overlay wrong mode:\n%s", overlay)
	}

	flux, err := os.ReadFile(filepath.Join(dir, "infra-object-storage.yaml"))
	if err != nil {
		t.Fatalf("Flux layer not written: %v", err)
	}
	if !strings.Contains(string(flux), "path: ./clusters/east1/object-storage") {
		t.Errorf("Flux layer wrong path:\n%s", flux)
	}

	platform, _ := os.ReadFile(filepath.Join(dir, "platform.yaml"))
	if !strings.Contains(string(platform), "- name: infra-object-storage") {
		t.Errorf("platform dependsOn not patched:\n%s", platform)
	}

	kust, _ := os.ReadFile(filepath.Join(dir, "kustomization.yaml"))
	if !strings.Contains(string(kust), "- infra-object-storage.yaml") {
		t.Errorf("kustomization resources not patched:\n%s", kust)
	}

	env, _ := os.ReadFile(filepath.Join(dir, "cluster-config.env"))
	for _, want := range []string{
		"OBJECT_STORAGE_MODE=rook-ceph-multi-node",
		"S3_HOSTNAME=s3.east1.example.com",
		"CEPH_NODE_1=host5-a", "CEPH_NODE_3_DEVICE=sdc",
	} {
		if !strings.Contains(string(env), want) {
			t.Errorf("env missing %q\nFULL:\n%s", want, env)
		}
	}
}

func TestBucketEncryptionBootstrapWiring(t *testing.T) {
	const cluster = "eu/dc1"
	repo := seedScaffold(t, cluster)
	for _, component := range bucketEncryptionComponents {
		dir := filepath.Join(repo, component.Path)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "kustomization.yaml"), []byte("kind: Component\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteObjectStorage(repo, cluster, "example.com", localSpec(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if planned, err := BucketEncryptionBootstrap(repo, cluster); err != nil || !planned {
		t.Fatalf("bucket encryption planning = %t, %v", planned, err)
	}
	dir := filepath.Join(repo, "clusters", cluster)
	for _, file := range []string{"infra-object-storage.yaml", "platform.yaml"} {
		contents, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || strings.Contains(string(contents), "-bootstrap") {
			t.Fatalf("SSE-S3 is already active before issuing credentials in %s, error = %v", file, err)
		}
	}
	for range 2 {
		if err := WriteBucketEncryption(repo, cluster, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	for file, component := range map[string]string{
		"infra-object-storage.yaml": "../../../../infrastructure/object-storage/components/rgw-sse-s3-bootstrap",
		"platform.yaml":             "./kube-dc/components/bucket-encryption-bootstrap",
	} {
		contents, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || strings.Count(string(contents), component) != 1 {
			t.Fatalf("want one %s in %s, error = %v", component, file, err)
		}
	}
}

func TestWriteObjectStorage_DisabledDegradedWiring(t *testing.T) {
	// OS-4 v2: disabled writes the DEGRADED wiring — the suspend env
	// key + the grafana-pg backup-path patches — but never the
	// storage wiring (no overlay, no Flux layer, no dependsOn: a
	// dangling dependsOn would block platform forever).
	repo := seedScaffold(t, "east1")
	if err := WriteObjectStorage(repo, "east1", "east1.example.com",
		ObjectStorageSpec{Mode: RookDisabled}, nil); err != nil {
		t.Fatalf("disabled wiring: %v", err)
	}
	dir := filepath.Join(repo, "clusters", "east1")

	// Storage wiring absent.
	if _, err := os.Stat(filepath.Join(dir, "object-storage")); !os.IsNotExist(err) {
		t.Error("disabled must not create the overlay dir")
	}
	if _, err := os.Stat(filepath.Join(dir, "infra-object-storage.yaml")); !os.IsNotExist(err) {
		t.Error("disabled must not write the Flux layer")
	}
	platform, _ := os.ReadFile(filepath.Join(dir, "platform.yaml"))
	if strings.Contains(string(platform), "- name: infra-object-storage") {
		t.Error("disabled must not patch platform dependsOn (dangling dependsOn blocks platform forever)")
	}

	// Degraded wiring present: suspend key + the three patch targets.
	env, _ := os.ReadFile(filepath.Join(dir, "cluster-config.env"))
	if !strings.Contains(string(env), "OBJECT_STORAGE_DISABLED=true") {
		t.Errorf("suspend key missing from env:\n%s", env)
	}
	for _, want := range []string{
		"patches:",
		"path: /spec/backup",
		"name: grafana-pg",
		"name: grafana-pg-backups",
		"name: grafana-pg-daily",
		"$patch: delete",
	} {
		if !strings.Contains(string(platform), want) {
			t.Errorf("platform.yaml missing degraded patch fragment %q\nFULL:\n%s", want, platform)
		}
	}

	// Idempotent: second run changes nothing (exact marker match).
	before := string(platform)
	if err := WriteObjectStorage(repo, "east1", "east1.example.com",
		ObjectStorageSpec{Mode: RookDisabled}, nil); err != nil {
		t.Fatalf("second disabled run: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "platform.yaml"))
	if before != string(after) {
		t.Error("second run must be a no-op (duplicate patches: block would be invalid YAML)")
	}
}

func TestPatchPlatformDisabled_ExistingPatchesBlock(t *testing.T) {
	lines := strings.Split(addClusterPlatformYAML, "\n")
	patched, changed, err := patchPlatformDisabledObjectStorage(lines)
	if err != nil || !changed {
		t.Fatalf("generated patches list: changed=%v err=%v", changed, err)
	}
	var doc struct {
		Spec struct {
			Patches []struct {
				Target struct{ Name string }
			}
		}
	}
	if err := yaml.Unmarshal([]byte(strings.Join(patched, "\n")), &doc); err != nil {
		t.Fatal(err)
	}
	if p := doc.Spec.Patches; len(p) != 4 || p[0].Target.Name != "kube-dc" || p[1].Target.Name != "grafana-pg" {
		t.Fatalf("generated and disabled patches must share one list: %+v", p)
	}
}

func TestPatchPlatformDisabled_UnsupportedPatchesBlockErrors(t *testing.T) {
	spec, body, _ := strings.Cut(addClusterPlatformYAML, "spec:\n")
	head, patches, _ := strings.Cut(addClusterPlatformYAML, "  patches:\n")
	version, tail, _ := strings.Cut(genPlatformYAML, "metadata:\n")
	metadata, specBody, _ := strings.Cut(tail, "spec:\n")
	for name, input := range map[string]string{
		"non-final patches list": addClusterPlatformYAML + "  wait: true\n",
		"four-space spec keys":   spec + "spec:\n" + indentLines(body, "  "),
		"six-space patch items":  head + "  patches:\n" + indentLines(patches, "  "),
		"trailing metadata":      version + "spec:\n" + specBody + "metadata:\n" + metadata,
		"merged patches list":    version + "metadata:\n" + metadata + "spec:\n  <<: {patches: []}\n" + specBody,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := patchPlatformDisabledObjectStorage(strings.Split(input, "\n")); err == nil {
				t.Fatal("unsupported patches layout must be refused")
			}
		})
	}
}

func TestWriteObjectStorage_StubModeErrors(t *testing.T) {
	repo := seedScaffold(t, "east1")
	err := WriteObjectStorage(repo, "east1", "east1.example.com",
		ObjectStorageSpec{Mode: RookExternalS3}, nil)
	if err == nil {
		t.Fatal("stub mode must error (defense in depth — Validate normally refuses it upstream)")
	}
}

func TestWriteObjectStorage_NestedName(t *testing.T) {
	repo := seedScaffold(t, "eu/dc1")
	spec := ObjectStorageSpec{Mode: RookCephPVC, StorageClass: "fast-ssd"}
	if err := WriteObjectStorage(repo, "eu/dc1", "eu-dc1.example.net", spec, nil); err != nil {
		t.Fatalf("WriteObjectStorage nested: %v", err)
	}
	overlay, err := os.ReadFile(filepath.Join(repo, "clusters", "eu", "dc1", "object-storage", "kustomization.yaml"))
	if err != nil {
		t.Fatalf("nested overlay not written: %v", err)
	}
	if !strings.Contains(string(overlay), "../../../../infrastructure/object-storage/modes/rook-ceph-pvc") {
		t.Errorf("nested overlay depth wrong:\n%s", overlay)
	}
}

// The exposure overlay's HTTPRoute names sectionName https-s3; the scaffold
// must emit the matching Gateway listener or a fresh install's S3 endpoint is
// dark by construction (mod, 2026-08-09 — every pre-existing cluster carried
// the listener as a hand-written patch, so no gate ever saw its absence).
func TestWriteS3ListenerPatch(t *testing.T) {
	dir := t.TempDir()
	seed := "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata:\n  name: platform\nspec:\n  path: ./clusters/pilot/platform\n"
	if err := os.WriteFile(filepath.Join(dir, "platform.yaml"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	env := "S3_HOSTNAME=s3.pilot.example.com\n"

	if err := writeS3ListenerPatch(dir, env, false, io.Discard); err != nil {
		t.Fatalf("writeS3ListenerPatch: %v", err)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "platform.yaml"))
	out := string(body)
	for _, want := range []string{"name: https-s3", `hostname: "s3.pilot.example.com"`,
		"s3-server-tls", s3ListenerMarker, "patches:"} {
		if !strings.Contains(out, want) {
			t.Errorf("platform.yaml missing %q after patch:\n%s", want, out)
		}
	}

	// Idempotent: a second run must not duplicate the entry.
	if err := writeS3ListenerPatch(dir, env, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	body2, _ := os.ReadFile(filepath.Join(dir, "platform.yaml"))
	if strings.Count(string(body2), "name: https-s3") != 1 {
		t.Errorf("second run duplicated the listener entry")
	}

	// Resume with a MOVED hostname must update the literal in place.
	if err := writeS3ListenerPatch(dir, "S3_HOSTNAME=objects.pilot.example.com\n", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	body3, _ := os.ReadFile(filepath.Join(dir, "platform.yaml"))
	if !strings.Contains(string(body3), `hostname: "objects.pilot.example.com"`) ||
		strings.Contains(string(body3), "s3.pilot.example.com") {
		t.Errorf("resumed run did not retarget the hostname:\n%s", string(body3))
	}

	// A CHANGEME hostname with exposure enabled is a refusal, not a silent skip.
	if err := writeS3ListenerPatch(dir, "S3_HOSTNAME=CHANGEME\n", false, io.Discard); err == nil {
		t.Error("CHANGEME S3_HOSTNAME must be refused when exposure is enabled")
	}
}

func TestWriteS3ListenerPatchAfterIndentlessScaffoldRewrite(t *testing.T) {
	dir := t.TempDir()
	// The managed-services scaffold re-encodes platform.yaml with an
	// indentless patches sequence before object storage adds its listener.
	seed := `apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: platform
spec:
  path: ./platform
  patches:
  - target:
      kind: HelmRelease
      name: kube-dc
    patch: "- op: add\n  path: /spec/values/backend/managedK8sInternalEndpoints\n  value: false\n"
`
	if err := os.WriteFile(filepath.Join(dir, "platform.yaml"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeS3ListenerPatch(dir, "S3_HOSTNAME=s3.pilot.example.com\n", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "platform.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Spec struct {
			Patches []struct {
				Patch string `yaml:"patch"`
			} `yaml:"patches"`
		} `yaml:"spec"`
	}
	if err := yaml.Unmarshal(body, &manifest); err != nil {
		t.Fatalf("scaffolded platform.yaml is invalid: %v", err)
	}
	if len(manifest.Spec.Patches) != 2 || !strings.Contains(manifest.Spec.Patches[1].Patch, "name: https-s3") {
		t.Fatalf("S3 listener not appended as a second patch: %+v", manifest.Spec.Patches)
	}
	if err := writeS3ListenerPatch(dir, "S3_HOSTNAME=objects.pilot.example.com\n", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	body, _ = os.ReadFile(filepath.Join(dir, "platform.yaml"))
	if err := yaml.Unmarshal(body, &manifest); err != nil {
		t.Fatalf("updated platform.yaml is invalid: %v", err)
	}
	if !strings.Contains(manifest.Spec.Patches[1].Patch, `hostname: "objects.pilot.example.com"`) {
		t.Fatalf("S3 listener hostname was not updated: %s", manifest.Spec.Patches[1].Patch)
	}
}
