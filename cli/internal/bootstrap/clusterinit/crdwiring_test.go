package clusterinit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
)

var (
	digestA = "sha256:" + strings.Repeat("a", 64)
	digestB = "sha256:" + strings.Repeat("b", 64)
)

// The layer is present exactly when the env pins a well-formed digest.
func TestCRDWiringNeedsTheLayerExactlyWithADigest(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, "cluster-config.env")
	layer := filepath.Join(dir, "kube-dc-crds.yaml")
	cases := []struct {
		name, body string
		layer      bool
		want       string // "" = accepted, else part of the error
	}{
		{"no pin, no layer", "KUBE_DC_VERSION=v1\n# KUBE_DC_CRDS_DIGEST=" + digestA + "\n", false, ""},
		{"a pin without the layer", "KUBE_DC_VERSION=v2\nKUBE_DC_CRDS_DIGEST=" + digestA + "\n", false, "wrote no kube-dc-crds.yaml"},
		{"a pin with the layer", "KUBE_DC_VERSION=v2\nKUBE_DC_CRDS_DIGEST=" + digestA + "\n", true, ""},
		{"the layer with an empty digest", "KUBE_DC_VERSION=v2\nKUBE_DC_CRDS_DIGEST=\n", true, "never become Ready"},
		{"the layer without a digest", "KUBE_DC_VERSION=v2\n", true, "never become Ready"},
		{"the layer with a malformed digest", "KUBE_DC_VERSION=v2\nKUBE_DC_CRDS_DIGEST=sha256:abc\n", true, "not a sha256 digest"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := os.WriteFile(env, []byte(c.body), 0o600); err != nil {
				t.Fatal(err)
			}
			_ = os.Remove(layer)
			if c.layer {
				if err := os.WriteFile(layer, []byte("kind: Kustomization\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := checkCRDWiring(dir, env)
			if c.want == "" && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("want %q, got %v", c.want, err)
			}
		})
	}
}

// The digest moves with KUBE_DC_VERSION: whichever layer sets the version
// decides it.
func TestTheCRDDigestMovesWithItsVersion(t *testing.T) {
	pins := map[string]string{"KUBE_DC_VERSION": "v2", "KUBE_DC_CRDS_DIGEST": digestA}
	cases := []struct {
		name            string
		pins, inherited map[string]string
		sets            map[string]string
		want, wantErr   string
	}{
		{"the release pins", pins, nil, nil, digestA, ""},
		{"no pins", nil, nil, nil, "", ""},
		{"a sibling's version without a digest drops the pins' digest",
			pins, map[string]string{"KUBE_DC_VERSION": "v1"}, nil, "", ""},
		{"a sibling's version with its digest",
			pins, map[string]string{"KUBE_DC_VERSION": "v3", "KUBE_DC_CRDS_DIGEST": digestB}, nil, digestB, ""},
		{"--set of the version alone is refused",
			pins, nil, map[string]string{"KUBE_DC_VERSION": "v4"}, "", "go together"},
		{"--set of the version with an empty digest: a chart that ships its CRDs",
			pins, nil, map[string]string{"KUBE_DC_VERSION": "v4", "KUBE_DC_CRDS_DIGEST": ""}, "", ""},
		{"--set of both", pins, map[string]string{"KUBE_DC_VERSION": "v1"},
			map[string]string{"KUBE_DC_VERSION": "v4", "KUBE_DC_CRDS_DIGEST": digestB}, digestB, ""},
		{"--set of the digest alone is refused", pins, nil,
			map[string]string{"KUBE_DC_CRDS_DIGEST": digestB}, "", "go together"},
		{"--set of an empty digest alone is refused", pins, nil,
			map[string]string{"KUBE_DC_CRDS_DIGEST": ""}, "", "go together"},
		{"a malformed digest", pins, nil,
			map[string]string{"KUBE_DC_VERSION": "v4", "KUBE_DC_CRDS_DIGEST": "sha256:ABC"}, "", "not sha256"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := resolveCRDDigest(c.pins, c.inherited, c.sets)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("want %q, got %v", c.wantErr, err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

// Inheritance takes the digest from the sibling the version comes from.
func TestInheritanceTakesTheCRDDigestWithItsVersion(t *testing.T) {
	now := time.Now()
	newer := SiblingCluster{Name: "cloud", ModTime: now, Env: map[string]string{"KUBE_DC_VERSION": "v2"}}
	older := SiblingCluster{Name: "stage", ModTime: now.Add(-time.Hour),
		Env: map[string]string{"KUBE_DC_VERSION": "v1", "KUBE_DC_CRDS_DIGEST": digestA}}
	got := InheritFromSiblings([]SiblingCluster{older, newer}).Defaults
	if got["KUBE_DC_VERSION"] != "v2" {
		t.Fatalf("version from %q", got["KUBE_DC_VERSION"])
	}
	if d, ok := got["KUBE_DC_CRDS_DIGEST"]; ok {
		t.Fatalf("an older sibling's digest %q went with a newer sibling's version", d)
	}
	newer.Env["KUBE_DC_CRDS_DIGEST"] = digestB + "  # the v2 artifact"
	got = InheritFromSiblings([]SiblingCluster{older, newer}).Defaults
	if got["KUBE_DC_VERSION"] != "v2" || got["KUBE_DC_CRDS_DIGEST"] != digestB {
		t.Fatalf("got %q %q", got["KUBE_DC_VERSION"], got["KUBE_DC_CRDS_DIGEST"])
	}
}

func TestWriteCRDDigestLeavesExactlyTheResolvedPin(t *testing.T) {
	env := filepath.Join(t.TempDir(), "cluster-config.env")
	body := "A=1\nKUBE_DC_VERSION=v2\nKUBE_DC_CRDS_DIGEST=" + digestA + "\nB=2\n"
	write := func() {
		if err := os.WriteFile(env, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		b, err := os.ReadFile(env)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write()
	if err := writeCRDDigest(env, digestB); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "A=1\nKUBE_DC_VERSION=v2\nKUBE_DC_CRDS_DIGEST="+digestB+"\nB=2\n" {
		t.Fatalf("set:\n%s", got)
	}
	write()
	if err := writeCRDDigest(env, ""); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "A=1\nKUBE_DC_VERSION=v2\nB=2\n" {
		t.Fatalf("removed:\n%s", got)
	}
}

func TestReadReleasePinsTrimsAndKnowsAbsence(t *testing.T) {
	repo := t.TempDir()
	if ReadReleasePins(repo) != nil {
		t.Fatal("an absent file must read as unknown (nil)")
	}
	if err := os.MkdirAll(filepath.Join(repo, "bootstrap"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# pins\r\nKUBE_DC_VERSION=v2\r\nKUBE_DC_CRDS_DIGEST=" + digestA + "\r\n\r\n"
	if err := os.WriteFile(filepath.Join(repo, "bootstrap/release-pins.env"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	pins := ReadReleasePins(repo)
	if pins["KUBE_DC_VERSION"] != "v2" || pins["KUBE_DC_CRDS_DIGEST"] != digestA || len(pins) != 2 {
		t.Fatalf("%q", pins)
	}
}

// The plan lists the layer for a resolved digest, marks it conditional while
// the starter's pins are unknown, and refuses a --set of the version alone.
func TestThePlanListsTheCRDLayerWithItsPin(t *testing.T) {
	layer := func(files []PlanFile) string {
		for _, f := range files {
			if strings.HasSuffix(f.Path, "/kube-dc-crds.yaml") {
				return f.Description
			}
		}
		return ""
	}
	o := east1Opts()
	if d := layer(filesForOptions(o, FleetState{ReleasePins: map[string]string{}})); d != "" {
		t.Fatalf("listed without a pin: %s", d)
	}
	if d := layer(filesForOptions(o, FleetState{})); !strings.Contains(d, "if the starter's release pins") {
		t.Fatalf("unknown pins must list the layer as conditional: %q", d)
	}
	if d := layer(filesForOptions(o, FleetState{ReleasePins: map[string]string{"KUBE_DC_CRDS_DIGEST": digestA}})); d == "" || strings.Contains(d, " if ") {
		t.Fatalf("a release pin: %q", d)
	}
	inherited := map[string]string{"KUBE_DC_VERSION": "v2", "KUBE_DC_CRDS_DIGEST": digestA}
	if d := layer(filesForOptions(o, FleetState{InheritedDefaults: inherited})); d == "" || strings.Contains(d, " if ") {
		t.Fatalf("an inherited pin: %q", d)
	}
	o.Sets["KUBE_DC_VERSION"] = "v9"
	if _, err := BuildPlan(o, FleetState{}); err == nil || !strings.Contains(err.Error(), "KUBE_DC_CRDS_DIGEST") {
		t.Fatalf("BuildPlan accepted --set KUBE_DC_VERSION alone: %v", err)
	}
}

// Scaffold hands add-cluster.sh the resolved digest, writes it into the env
// and refuses a script that did not write the layer for it.
func TestScaffoldResolvesTheCRDDigestAndChecksItsLayer(t *testing.T) {
	run := func(t *testing.T, honour bool, sets, inherited map[string]string) (string, string, error) {
		repo := t.TempDir()
		if err := os.MkdirAll(filepath.Join(repo, "clusters"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeStarterScaffoldSources(t, repo)
		if err := os.MkdirAll(filepath.Join(repo, "bootstrap"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "bootstrap/release-pins.env"),
			[]byte("KUBE_DC_VERSION=v2\nKUBE_DC_CRDS_DIGEST="+digestA+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runner := &fakeScriptRunner{fleetRoot: repo, lines: []ports.Line{{Stream: ports.StreamExit, Text: "0", Time: time.Now()}}}
		runner.onRun = func(clusterDir string) error {
			// What add-cluster.sh writes: the template plus the release pins,
			// and the layer for the digest it was handed (honour) or, as a
			// script from before the handoff, for none.
			if err := os.MkdirAll(clusterDir, 0o755); err != nil {
				return err
			}
			env := "CLUSTER_NAME=east1\nDOMAIN=kdc.east1.example.com\nEXT_NET_VLAN_ID=CHANGEME\nEXT_NET_INTERFACE=CHANGEME\n" +
				"KUBE_DC_VERSION=v2\nKUBE_DC_CRDS_DIGEST=" + digestA + "\n"
			files := map[string]string{
				"cluster-config.env":  env,
				"infrastructure.yaml": "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata:\n  name: infra-cni\n  namespace: flux-system\n",
				"kustomization.yaml":  "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - flux-system\n  - infrastructure.yaml\n  - platform.yaml\n  - secrets.enc.yaml\n",
				"secrets.enc.yaml":    "apiVersion: v1\nstringData:\n    K: ENC[AES256_GCM,data:abc,iv:xyz,type:str]\nsops:\n    mac: ENC[AES256_GCM,data:mac,iv:miv]\n",
			}
			if d := runner.calls[len(runner.calls)-1].Env[ScaffoldCRDDigestEnv]; honour && d != "" {
				files["kube-dc-crds.yaml"] = "kind: Kustomization\n"
			}
			for name, body := range files {
				if err := os.WriteFile(filepath.Join(clusterDir, name), []byte(body), 0o644); err != nil {
					return err
				}
			}
			return nil
		}
		all := map[string]string{"EXT_NET_VLAN_ID": "1103", "EXT_NET_INTERFACE": "bond0",
			"EXT_PUBLIC_VLAN_ID": "1100", "EXT_PUBLIC_CIDR": "203.0.113.48/29", "EXT_PUBLIC_GATEWAY": "203.0.113.49"}
		for k, v := range sets {
			all[k] = v
		}
		err := Scaffold(context.Background(), ScaffoldOptions{
			Plan:      &Plan{ClusterName: "east1", Domain: "kdc.east1.example.com", Preset: PresetCloudPublicVLAN, InheritedDefaults: inherited},
			FleetRepo: repo, NodeExternalIP: "203.0.113.52", Sets: all, Runner: runner,
		})
		handed := ""
		if len(runner.calls) > 0 {
			handed = runner.calls[0].Env[ScaffoldCRDDigestEnv]
		}
		body, _ := os.ReadFile(filepath.Join(repo, "clusters/east1/cluster-config.env"))
		return handed, string(body), err
	}
	t.Run("the release pins' digest, with its layer", func(t *testing.T) {
		handed, env, err := run(t, true, nil, nil)
		if err != nil || handed != digestA || !strings.Contains(env, "KUBE_DC_CRDS_DIGEST="+digestA+"\n") {
			t.Fatalf("handed %q, err %v\n%s", handed, err, env)
		}
	})
	t.Run("an explicit chart that ships its CRDs: no digest, no layer", func(t *testing.T) {
		handed, env, err := run(t, true, map[string]string{"KUBE_DC_VERSION": "v1", "KUBE_DC_CRDS_DIGEST": ""}, nil)
		if err != nil || handed != "" || strings.Contains(env, "KUBE_DC_CRDS_DIGEST") || !strings.Contains(env, "KUBE_DC_VERSION=v1") {
			t.Fatalf("handed %q, err %v\n%s", handed, err, env)
		}
	})
	t.Run("a sibling's version without a digest drops the pins' digest", func(t *testing.T) {
		handed, env, err := run(t, true, nil, map[string]string{"KUBE_DC_VERSION": "v1"})
		if err != nil || handed != "" || strings.Contains(env, "KUBE_DC_CRDS_DIGEST") || !strings.Contains(env, "KUBE_DC_VERSION=v1\n") {
			t.Fatalf("handed %q, err %v\n%s", handed, err, env)
		}
	})
	t.Run("a sibling's version with its digest", func(t *testing.T) {
		handed, env, err := run(t, true, nil, map[string]string{"KUBE_DC_VERSION": "v3", "KUBE_DC_CRDS_DIGEST": digestB})
		if err != nil || handed != digestB || strings.Count(env, "KUBE_DC_CRDS_DIGEST=") != 1 ||
			!strings.Contains(env, "KUBE_DC_VERSION=v3\nKUBE_DC_CRDS_DIGEST="+digestB+"\n") {
			t.Fatalf("handed %q, err %v\n%s", handed, err, env)
		}
	})
	t.Run("a script that ignores the handoff is refused", func(t *testing.T) {
		if _, _, err := run(t, false, nil, nil); err == nil || !strings.Contains(err.Error(), "wrote no kube-dc-crds.yaml") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("--set of the version alone stops before the script", func(t *testing.T) {
		handed, _, err := run(t, true, map[string]string{"KUBE_DC_VERSION": "v1"}, nil)
		if err == nil || handed != "" || !strings.Contains(err.Error(), "go together") {
			t.Fatalf("handed %q, err %v", handed, err)
		}
	})
}
