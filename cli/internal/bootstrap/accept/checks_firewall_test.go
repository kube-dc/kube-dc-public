package accept

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestFirewallRequiresEveryNode(t *testing.T) {
	k := healthy()
	ds := k.objects["apps/v1/daemonsets"][0]
	ds["status"].(map[string]any)["numberAvailable"] = 1
	if c := find(t, run(t, k), "host/firewall"); c.Outcome != Fail || !c.Required {
		t.Fatal(c)
	}
}

func TestIndependentPortEvidence(t *testing.T) {
	k := healthy()
	k.stage("/v1/nodes", map[string]any{"status": map[string]any{"addresses": []any{map[string]any{"type": "ExternalIP", "address": "192.0.2.1"}}}}, map[string]any{})
	ds := k.objects["apps/v1/daemonsets"][0]
	var env []any
	for name, value := range map[string]string{"MODE": "enforce", "TRUSTED": "10.0.0.0/24", "PODS": "10.100.0.0/16", "JOIN": "172.30.0.0/22", "TCP": "8443"} {
		env = append(env, map[string]any{"name": name, "value": value})
	}
	ds["spec"].(map[string]any)["template"].(map[string]any)["spec"] = map[string]any{"containers": []any{map[string]any{"name": "firewall", "env": env}}}
	path := t.TempDir() + "/report.json"
	for _, tc := range []struct {
		source string
		ports  []uint16
		want   Outcome
	}{
		{"192.0.2.2", []uint16{22, 8443}, Pass}, {"10.0.0.1", []uint16{22}, Skipped}, {"192.0.2.2", []uint16{9100}, Fail},
	} {
		b, _ := json.Marshal(HostPortReport{ObservedAt: time.Now(), Source: tc.source, Complete: true, OpenTCP: map[string][]uint16{"192.0.2.1": tc.ports}})
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		_, c := checkHostFirewall(t.Context(), Options{K8s: k, HostPortReport: path})
		if c.Outcome != tc.want {
			t.Fatal(c)
		}
	}
}

func TestObservationIsNotReleaseAcceptance(t *testing.T) {
	k := healthy()
	ds := k.objects["apps/v1/daemonsets"][0]
	ds["spec"].(map[string]any)["template"].(map[string]any)["metadata"].(map[string]any)["labels"].(map[string]any)["mode"] = "observe"
	if c := find(t, run(t, k), "host/firewall"); c.Outcome != Fail || !c.Required || c.Detail != "observation or canary in progress" {
		t.Fatal(c)
	}
}
