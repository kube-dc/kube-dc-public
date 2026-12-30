/*
Copyright Kube-DC 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package clusterinit

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestNATGatewayReturnPath(t *testing.T) {
	dir := t.TempDir()
	write := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const original = `spec:
  components:
    - ../components/host-bind
    - ../components/address-node
  patches:
    - target:
        kind: ListenerSet
      patch: "[]"
  prune: false
`
	write("platform-edge.yaml", original)
	write("cluster-config.env", "INGRESS_ADDRESS_LAYER=none\n")
	opts := ScaffoldOptions{Plan: &Plan{Mode: ModeInstall}, SingleIPNAT: true, PublicEndpointIP: "203.0.113.44", NodeExternalIP: "10.12.0.4"}
	apply := func() error { return wireNATGatewayReturnPath(dir, opts, io.Discard) }
	read := func() string {
		b, err := os.ReadFile(filepath.Join(dir, "platform-edge.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, ip := range []string{"", "10.12.0.4", "0.0.0.0", "127.0.0.1", "bad"} {
		opts.PublicEndpointIP = ip
		if apply() == nil {
			t.Fatalf("accepted %q", ip)
		}
	}
	opts.PublicEndpointIP = "203.0.113.44"
	opts.SingleIPNAT = false
	if err := apply(); err != nil || read() != original {
		t.Fatalf("direct install changed: %v", err)
	}
	opts.SingleIPNAT = true
	opts.Plan.Mode = ModeResume
	if err := apply(); err != nil || read() != original {
		t.Fatalf("resume changed: %v", err)
	}
	opts.Plan.Mode = ModeInstall
	write("cluster-config.env", "INGRESS_ADDRESS_LAYER=metallb-l2\n")
	if err := apply(); err != nil || read() != original {
		t.Fatalf("VIP changed: %v", err)
	}
	write("cluster-config.env", "INGRESS_ADDRESS_LAYER=none\n")
	for i := 0; i < 2; i++ {
		if err := apply(); err != nil {
			t.Fatal(err)
		}
	}
	var got struct {
		Spec struct {
			Patches []struct {
				Target struct{ Kind string }
				Patch  string
			}
		}
	}
	if err := yaml.Unmarshal([]byte(read()), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Spec.Patches) != 2 || got.Spec.Patches[0].Target.Kind != "ListenerSet" || got.Spec.Patches[1].Target.Kind != "EnvoyProxy" {
		t.Fatal(read())
	}
	patch := got.Spec.Patches[1].Patch
	if !strings.Contains(patch, "/spec/provider/kubernetes/envoyService/patch/value/spec/externalIPs/-") || !strings.Contains(patch, opts.PublicEndpointIP) || strings.Contains(patch, "6443") {
		t.Fatal(patch)
	}
	opts.PublicEndpointIP = "203.0.113.45"
	if apply() == nil {
		t.Fatal("silently reused a different address")
	}
}

// Exercise the actual edge and host-bind components when a release checkout
// of the Fleet starter is available. The fresh starter has no patches yet.
func TestNATReturnPathWithStarter(t *testing.T) {
	source := os.Getenv("KDC_TEST_STARTER_EDGE")
	if source == "" {
		t.Skip("set KDC_TEST_STARTER_EDGE to the starter gateway-config directory")
	}
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	overlay := t.TempDir()
	if err := os.WriteFile(filepath.Join(overlay, "cluster-config.env"), []byte("INGRESS_ADDRESS_LAYER=none\n"), 0600); err != nil {
		t.Fatal(err)
	}
	edge := filepath.Join(overlay, "platform-edge.yaml")
	const initial = `spec:
  components:
    - ../components/host-bind
    - ../components/address-node
    - ../components/platform-listenerset/edge
    - ../components/platform-listenerset/starter-edge
`
	if err := os.WriteFile(edge, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	opts := ScaffoldOptions{Plan: &Plan{Mode: ModeInstall}, SingleIPNAT: true, PublicEndpointIP: "203.0.113.44", NodeExternalIP: "10.12.0.4"}
	if err := wireNATGatewayReturnPath(overlay, opts, io.Discard); err != nil {
		t.Fatal(err)
	}
	patched, err := os.ReadFile(edge)
	if err != nil {
		t.Fatal(err)
	}
	var ks struct{ Spec map[string]any }
	if err := yaml.Unmarshal(patched, &ks); err != nil {
		t.Fatal(err)
	}
	extra, err := yaml.Marshal(ks.Spec)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(root, "edge", "kustomization.yaml"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(append([]byte("\n"), extra...)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "kustomize", "build", "--load-restrictor", "LoadRestrictionsNone", filepath.Join(root, "edge")).CombinedOutput()
	if err != nil {
		t.Fatalf("render: %v: %.300s", err, out)
	}
	proxyFound, webFound := false, false
	for _, doc := range strings.Split(string(out), "\n---") {
		var obj struct {
			Kind string
			Spec map[string]any
		}
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil {
			t.Fatal(err)
		}
		switch obj.Kind {
		case "EnvoyProxy":
			var value any = obj.Spec
			for _, key := range []string{"provider", "kubernetes", "envoyService", "patch", "value", "spec", "externalIPs"} {
				m, ok := value.(map[string]any)
				if !ok {
					t.Fatalf("missing field before %q", key)
				}
				value = m[key]
			}
			ips, ok := value.([]any)
			if !ok || len(ips) != 2 || ips[0] != "${NODE_EXTERNAL_IP}" || ips[1] != opts.PublicEndpointIP {
				t.Fatalf("unexpected gateway addresses: %v", value)
			}
			proxyFound = true
		case "Gateway", "ListenerSet":
			listeners, _ := obj.Spec["listeners"].([]any)
			for _, entry := range listeners {
				listener, _ := entry.(map[string]any)
				if listener["port"] == 6443 {
					t.Fatal("the gateway must not route the Kubernetes API")
				}
				if listener["port"] == 80 {
					webFound = true
				}
			}
		}
	}
	if !webFound || !proxyFound {
		t.Fatalf("missing HTTP listener or proxy: %t %t", webFound, proxyFound)
	}
}
