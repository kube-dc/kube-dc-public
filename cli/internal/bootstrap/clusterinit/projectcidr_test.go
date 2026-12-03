package clusterinit

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestProjectCIDREndpointReservations(t *testing.T) {
	const platform = `apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: platform
spec:
  patches:
  - target:
      kind: HelmRelease
      name: kube-dc
    patch: |
      - op: add
        path: /spec/values/backend/managedK8sWorkerMTU
        value: 1400
`
	cases := []struct {
		name     string
		mode     Mode
		public   string
		arriving string
		env      string
		want     []string
	}{
		{
			name: "fresh install reserves the private front door",
			mode: ModeInstall, public: "203.0.113.8", arriving: "10.0.2.2",
			env:  "NODE_EXTERNAL_IP=10.0.2.2\nKUBE_API_ARRIVAL_IP=10.0.2.2\nENVOY_GATEWAY_INTERNAL_VIP=100.65.0.64\nKUBE_API_INTERNAL_VIP=10.2.0.9\nNODE_CIDR=10.0.0.0/16\n",
			want: []string{"10.0.2.2/32", "10.2.0.9/32", "100.65.0.64/32", "203.0.113.8/32"},
		},
		{name: "IPv6 and absent addresses", mode: ModeInstall, public: "2001:db8::1", env: "METALLB_FLOATING_IP=\n"},
		{name: "adopt", mode: ModeAdopt, public: "10.0.2.2"},
		{name: "resume", mode: ModeResume, public: "10.0.2.2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "platform.yaml")
			if err := os.WriteFile(path, []byte(platform), 0o644); err != nil {
				t.Fatal(err)
			}
			if tc.mode == ModeInstall {
				if err := os.WriteFile(filepath.Join(dir, "cluster-config.env"), []byte(tc.env), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 { // Reapplying the same generation does not duplicate its patch.
				if err := writeProjectCIDREndpointReservations(dir, tc.mode, tc.public, tc.arriving); err != nil {
					t.Fatal(err)
				}
			}
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == nil {
				if string(body) != platform {
					t.Fatalf("platform changed unexpectedly:\n%s", body)
				}
				return
			}
			var outer struct {
				Spec struct {
					Patches []struct{ Patch string }
				}
			}
			if err := yaml.Unmarshal(body, &outer); err != nil {
				t.Fatal(err)
			}
			if len(outer.Spec.Patches) != 2 {
				t.Fatalf("expected the original patch and new reservations:\n%s", body)
			}
			var patch struct {
				Spec struct {
					Values struct {
						Backend struct {
							ProjectCIDR struct {
								ReservedPlatformEndpoints []string `yaml:"reservedPlatformEndpoints"`
							} `yaml:"projectCidr"`
						}
					}
				}
			}
			if err := yaml.Unmarshal([]byte(outer.Spec.Patches[1].Patch), &patch); err != nil {
				t.Fatal(err)
			}
			if got := patch.Spec.Values.Backend.ProjectCIDR.ReservedPlatformEndpoints; !slices.Equal(got, tc.want) {
				t.Fatalf("reserved endpoints = %v, want %v", got, tc.want)
			}
		})
	}
}
