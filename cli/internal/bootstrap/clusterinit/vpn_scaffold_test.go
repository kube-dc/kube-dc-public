package clusterinit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --vpn reaches add-cluster.sh only through SCAFFOLD_VPN, and a starter that
// cannot read it is refused before the script runs: it would install without
// VPN and say nothing.
func TestScaffoldHandsVPNToTheStarter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		script  string
		vpn     bool
		wantEnv string // "" = not set
		wantErr string
	}{
		{name: "VPN off", script: vpnEdgeCapability + "\n"},
		{name: "VPN off, older starter", script: "# add-cluster.sh\n"},
		{name: "VPN on, capable starter", script: vpnEdgeCapability + "\n", vpn: true, wantEnv: "true"},
		{name: "VPN on, older starter", script: "# add-cluster.sh\n", vpn: true, wantErr: "vpn-edge-v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fleet := t.TempDir()
			if err := os.MkdirAll(filepath.Join(fleet, "bootstrap"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fleet, "bootstrap/add-cluster.sh"), []byte(tc.script), 0o644); err != nil {
				t.Fatal(err)
			}
			runner := &fakeScriptRunner{runErr: errors.New("stop after env capture")}
			var out bytes.Buffer
			err := Scaffold(context.Background(), ScaffoldOptions{
				Plan:      &Plan{ClusterName: "demo", Domain: "example.test", VPN: tc.vpn},
				FleetRepo: fleet, NodeExternalIP: "192.0.2.10", Runner: runner, Out: &out,
			})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || len(runner.calls) != 0 {
					t.Fatalf("want refusal before the script, got %v and %d calls", err, len(runner.calls))
				}
				return
			}
			if len(runner.calls) != 1 {
				t.Fatalf("script not invoked: %v", err)
			}
			got, set := runner.calls[0].Env[ScaffoldVPNEnv]
			if got != tc.wantEnv || set != (tc.wantEnv != "") {
				t.Errorf("%s = %q (set %v), want %q", ScaffoldVPNEnv, got, set, tc.wantEnv)
			}
		})
	}
}

// The reviewed plan carries --vpn to the scaffold and shows what it adds, and
// a plan without VPN serializes exactly as before (its hash is unchanged).
func TestPlanCarriesVPNToTheScaffold(t *testing.T) {
	o := east1Opts()
	o.InstallationKind = "kube-dc"
	without, err := BuildPlan(o, east1Fleet())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(without)
	if err != nil {
		t.Fatal(err)
	}
	if without.VPN || strings.Contains(string(encoded), `"vpn"`) {
		t.Fatalf("a plan without VPN records vpn: %s", encoded)
	}
	var plain bytes.Buffer
	without.Render(&plain)
	if strings.Contains(plain.String(), "VPN") || strings.Contains(plain.String(), vpnEdgeLayerFileName) {
		t.Fatalf("a plan without VPN mentions it:\n%s", plain.String())
	}

	o.VPN = true
	with, err := BuildPlan(o, east1Fleet())
	if err != nil {
		t.Fatal(err)
	}
	if !with.VPN || with.PlanHash == without.PlanHash {
		t.Fatalf("--vpn not on the reviewed plan: %+v", with)
	}
	var shown bytes.Buffer
	with.Render(&shown)
	for _, want := range []string{
		"VPN access: on",
		"platform-vpn/edge",
		"clusters/" + with.ClusterName + "/" + vpnEdgeLayerFileName,
		VPNSharedNetworkTypeKey,
	} {
		if !strings.Contains(shown.String(), want) {
			t.Errorf("the plan does not show %q:\n%s", want, shown.String())
		}
	}
}

// A plan saved without --vpn has to be reviewed again before VPN is applied,
// and the other way round.
func TestApplyPlanRefusesAPlanThatDidNotReviewVPN(t *testing.T) {
	o := east1Opts()
	o.VPN = true
	plan, err := BuildPlan(o, east1Fleet())
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyApplyPlanInput(plan, o); err != nil {
		t.Fatalf("the reviewed plan was refused: %v", err)
	}
	plan.VPN = false
	if err := VerifyApplyPlanInput(plan, o); !errors.Is(err, ErrPlanInputDrift) || !strings.Contains(err.Error(), "VPN") {
		t.Fatalf("a plan without VPN applied with --vpn: %v", err)
	}
	plan.VPN = true
	o.VPN = false
	if err := VerifyApplyPlanInput(plan, o); !errors.Is(err, ErrPlanInputDrift) {
		t.Fatalf("a plan with VPN applied without --vpn: %v", err)
	}
}

// VPN uses the managed SSH access runtime: the combinations that leave it out
// are refused, and so are VPN keys that nothing would read or Flux could not
// write as text.
func TestValidateVPN(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mutate  func(*InitOptions)
		wantErr string // "" = accepted
		// complete: the options carry every key of their preset, so the
		// answer comes from the merged values and not from a preset error.
		complete bool
	}{
		{name: "off", mutate: func(o *InitOptions) {}},
		{name: "on", mutate: func(o *InitOptions) { o.VPN = true; o.InstallationKind = "kube-dc" }},
		{name: "on, kind not yet given", mutate: func(o *InitOptions) { o.VPN = true }},
		{name: "on without VMs", mutate: func(o *InitOptions) { o.VPN = true; o.NoKubeVirt = true }, wantErr: "--no-kubevirt"},
		{name: "on for CloudSigma", mutate: func(o *InitOptions) { o.VPN = true; o.InstallationKind = "cloudsigma" }, wantErr: "--installation-kind=kube-dc"},
		{name: "network type cloud", mutate: func(o *InitOptions) { o.VPN = true; o.Sets[VPNSharedNetworkTypeKey] = "cloud" }},
		{name: "network type public with a public network", mutate: func(o *InitOptions) {
			o.VPN = true
			o.Preset = PresetCloudPublicVLAN
			o.Sets[VPNSharedNetworkTypeKey] = "public"
			o.Sets["EXT_PUBLIC_VLAN_ID"] = "1104"
			o.Sets["EXT_PUBLIC_CIDR"] = "203.0.113.48/29"
			o.Sets["EXT_PUBLIC_GATEWAY"] = "203.0.113.49"
		}, complete: true},
		{name: "network type public, custom preset with a public network", mutate: func(o *InitOptions) {
			o.VPN = true
			o.Preset = PresetCustom
			o.Sets[VPNSharedNetworkTypeKey] = "public"
			o.Sets["EXT_PUBLIC_CIDR"] = "203.0.113.48/29"
		}},
		{name: "network type public, custom preset with no public network", mutate: func(o *InitOptions) {
			o.VPN = true
			o.Preset = PresetCustom
			o.Sets[VPNSharedNetworkTypeKey] = "public"
		}, wantErr: "needs a public external network"},
		{name: "network type public, a preset without the public network layer", mutate: func(o *InitOptions) {
			o.VPN = true
			o.Preset = PresetCloudVLAN
			o.Sets[VPNSharedNetworkTypeKey] = "public"
			o.Sets["EXT_PUBLIC_CIDR"] = "203.0.113.48/29"
		}, wantErr: "needs a public external network"},
		{name: "network type public on a public external network", mutate: func(o *InitOptions) {
			o.VPN = true
			o.Preset = PresetCloudVLAN
			o.Sets[VPNSharedNetworkTypeKey] = "public"
			o.Sets["EXT_NET_TYPE"] = "public"
		}},
		{name: "network type public with no public network", mutate: func(o *InitOptions) {
			o.VPN = true
			o.Preset = PresetCloudVLAN
			o.Sets[VPNSharedNetworkTypeKey] = "public"
		}, wantErr: "needs a public external network"},
		{name: "network type unknown", mutate: func(o *InitOptions) { o.VPN = true; o.Sets[VPNSharedNetworkTypeKey] = "internet" }, wantErr: "must be public or cloud"},
		{name: "network type empty", mutate: func(o *InitOptions) { o.VPN = true; o.Sets[VPNSharedNetworkTypeKey] = "" }, wantErr: "must be public or cloud"},
		{name: "host name", mutate: func(o *InitOptions) { o.VPN = true; o.Sets[VPNAdvertisedHostKey] = "vpn.example.com" }},
		{name: "host address", mutate: func(o *InitOptions) { o.VPN = true; o.Sets[VPNAdvertisedHostKey] = "203.0.113.7" }},
		{name: "host empty", mutate: func(o *InitOptions) { o.VPN = true; o.Sets[VPNAdvertisedHostKey] = "" }},
		{name: "host with port", mutate: func(o *InitOptions) { o.VPN = true; o.Sets[VPNAdvertisedHostKey] = "vpn.example.com:51820" }, wantErr: "host name"},
		{name: "host with YAML", mutate: func(o *InitOptions) { o.VPN = true; o.Sets[VPNAdvertisedHostKey] = "x\"\n  enabled: false" }, wantErr: "host name"},
		{name: "host in capitals", mutate: func(o *InitOptions) { o.VPN = true; o.Sets[VPNAdvertisedHostKey] = "VPN.example.com" }, wantErr: "host name"},
		{name: "network type without --vpn", mutate: func(o *InitOptions) { o.Sets[VPNSharedNetworkTypeKey] = "public" }, wantErr: "needs --vpn"},
		{name: "host without --vpn", mutate: func(o *InitOptions) { o.Sets[VPNAdvertisedHostKey] = "vpn.example.com" }, wantErr: "needs --vpn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := east1Opts()
			tc.mutate(o)
			if tc.complete {
				if _, err := EnvMapFor(o.Preset, o.Sets); err != nil {
					t.Fatalf("the case is not a complete installation: %v", err)
				}
			}
			errs := strings.Join(validateVPN(o), "; ")
			if tc.wantErr == "" && errs != "" {
				t.Fatalf("refused: %s", errs)
			}
			if tc.wantErr != "" && !strings.Contains(errs, tc.wantErr) {
				t.Fatalf("want %q, got %q", tc.wantErr, errs)
			}
			// The whole-options validation reports the same refusal.
			if err := o.ValidateFields(); tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("ValidateFields: want %q, got %v", tc.wantErr, err)
			}
		})
	}
}

// The shared VPN address comes from the installation's default EIp network,
// which only the merged preset and --set values know. add-cluster.sh writes
// "public"; the installer corrects it, and an explicit --set wins.
func TestPostProcessSetsTheVPNSharedNetworkType(t *testing.T) {
	const script = `CLUSTER_NAME=demo
DOMAIN=example.test
DEFAULT_EIP_NETWORK_TYPE=public
VPN_SHARED_NETWORK_TYPE=public
VPN_ADVERTISED_HOST=
`
	for _, tc := range []struct {
		name   string
		preset Preset
		vpn    bool
		script string
		sets   map[string]string
		want   string
	}{
		{name: "public network", preset: PresetCloudPublicVLAN, vpn: true, script: script, want: "VPN_SHARED_NETWORK_TYPE=public"},
		{name: "cloud network only", preset: PresetCloudVLAN, vpn: true, script: script, want: "VPN_SHARED_NETWORK_TYPE=cloud"},
		{name: "default EIp network set to cloud", preset: PresetCloudPublicVLAN, vpn: true, script: script,
			sets: map[string]string{defaultEIPNetworkTypeKey: "cloud"}, want: "VPN_SHARED_NETWORK_TYPE=cloud"},
		{name: "explicit set wins", preset: PresetCloudVLAN, vpn: true, script: script,
			sets: map[string]string{VPNSharedNetworkTypeKey: "public"}, want: "VPN_SHARED_NETWORK_TYPE=public"},
		{name: "VPN off writes nothing", preset: PresetCloudVLAN, script: "CLUSTER_NAME=demo\nDOMAIN=example.test\n", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cluster-config.env")
			if err := os.WriteFile(path, []byte(tc.script), 0o644); err != nil {
				t.Fatal(err)
			}
			sets := map[string]string{"EXT_NET_VLAN_ID": "1103", "EXT_NET_INTERFACE": "bond0",
				"EXT_PUBLIC_VLAN_ID": "1100", "EXT_PUBLIC_CIDR": "203.0.113.48/29", "EXT_PUBLIC_GATEWAY": "203.0.113.49"}
			for k, v := range tc.sets {
				sets[k] = v
			}
			plan := &Plan{Preset: tc.preset, ClusterName: "demo", VPN: tc.vpn}
			if err := postProcessClusterConfig(path, plan, sets, ""); err != nil {
				t.Fatalf("postProcess: %v", err)
			}
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, line := range strings.Split(string(body), "\n") {
				if strings.HasPrefix(line, VPNSharedNetworkTypeKey+"=") {
					got = append(got, line)
				}
			}
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("VPN off wrote %v", got)
				}
				return
			}
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("got %v, want %s\n%s", got, tc.want, body)
			}
		})
	}
}

// --vpn round-trips through the input spec (KUBE_DC_INIT_VPN), and a clone of
// a sibling with VPN does not carry the sibling's VPN keys.
func TestVPNInputSpecAndClone(t *testing.T) {
	o := east1Opts()
	o.VPN = true
	exported := ExportMap(o)
	if exported[KeyVPN] != "true" {
		t.Fatalf("%s not exported: %v", KeyVPN, exported[KeyVPN])
	}
	if !IsOrchestrationKey(KeyVPN) {
		t.Fatalf("%s is not an orchestration key", KeyVPN)
	}
	back := east1Opts()
	ImportMap(back, map[string]string{KeyVPN: "true"}, func(string) bool { return false })
	if !back.VPN {
		t.Fatal("KUBE_DC_INIT_VPN=true did not turn --vpn on")
	}
	flagged := east1Opts()
	ImportMap(flagged, map[string]string{KeyVPN: "true"}, func(flag string) bool { return flag == "vpn" })
	if flagged.VPN {
		t.Fatal("an explicit --vpn=false lost to the input spec")
	}
	if off := ExportMap(east1Opts()); off[KeyVPN] != "" {
		t.Fatalf("VPN off exported %s=%q", KeyVPN, off[KeyVPN])
	}
	for _, k := range vpnKeys {
		if !denyImport(k) {
			t.Errorf("a clone would carry the sibling's %s", k)
		}
	}
	clone := east1Opts()
	ImportMap(clone, map[string]string{VPNSharedNetworkTypeKey: "public", VPNAdvertisedHostKey: "vpn.sibling.example"},
		func(string) bool { return false })
	for _, k := range vpnKeys {
		if _, carried := clone.Sets[k]; carried {
			t.Errorf("a clone carried the sibling's %s", k)
		}
	}
}

// A resume writes nothing: --vpn on an overlay scaffolded without it is
// refused instead of being dropped.
func TestCheckVPNOnResume(t *testing.T) {
	fleet := t.TempDir()
	dir := filepath.Join(fleet, "clusters", "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CheckVPNOnResume(fleet, "demo", false); err != nil {
		t.Fatalf("a resume without --vpn was refused: %v", err)
	}
	err := CheckVPNOnResume(fleet, "demo", true)
	if !errors.Is(err, ErrVPNChangeOnResume) || !strings.Contains(err.Error(), "docs/platform/vpn.md") {
		t.Fatalf("--vpn on an overlay without VPN: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, vpnEdgeLayerFileName), []byte("# vpn edge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckVPNOnResume(fleet, "demo", true); err != nil {
		t.Fatalf("a resume of an overlay with VPN was refused: %v", err)
	}
}
