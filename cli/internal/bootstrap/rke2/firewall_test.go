package rke2

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
)

func TestFirewallInventoryBeforeJoin(t *testing.T) {
	primary := ports.SSHHost{Hostname: "192.0.2.1", User: "operator"}
	fixture := `{"items":[{"metadata":{"name":"first","labels":{"node-role.kubernetes.io/control-plane":""}},"status":{"addresses":[{"type":"InternalIP","address":"192.0.2.1"}]}},{"metadata":{"name":"worker"},"status":{"addresses":[{"type":"InternalIP","address":"192.0.2.2"}]}}]}`
	ssh := &fakeSSH{runs: map[string]string{"get nodes -o json": fixture}}
	settings := map[string]string{"POD_CIDR": "10.100.0.0/16"}
	if err := prepareJoin(t.Context(), ssh, primary, "192.0.2.1", "192.0.2.3", true, settings, joinPolicy{Host: true, OVN: true}); err != nil {
		t.Fatal(err)
	}
	if settings["KDC_OVN_GUARD_SERVERS"] != "192.0.2.1,192.0.2.3" || settings["KDC_OVN_GUARD_NODES"] != "192.0.2.1,192.0.2.2,192.0.2.3" {
		t.Fatal(settings)
	}
	if len(ssh.ranCmds) != 5 || ssh.ranCmds[1] != "sudo -n true" || !strings.Contains(ssh.ranCmds[2], "upgrade --servers") || !strings.Contains(ssh.ranCmds[3], `'{"add":["192.0.2.3"]}'`) {
		t.Fatal("missing peer updates")
	}
	// Exercise the exact Go wire format through the embedded host command,
	// with temporary files and no host or network operations.
	t.Run("embedded peers", func(t *testing.T) {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Skip("python3 unavailable")
		}
		_, suffix, _ := strings.Cut(ssh.ranCmds[3], "peers --json '")
		payload, _, ok := strings.Cut(suffix, "' <<'KDC_FIREWALL'")
		if !ok {
			t.Fatal("missing peers command")
		}
		check := `
import sys
ROOT = Path(sys.argv[1])
STATE = ROOT / "state"
JOINING = ROOT / "joining"
STATE.write_text(json.dumps({"config":{"nodes":"192.0.2.1,192.0.2.2","interfaces":"old","peers":"old"}}))
sys.argv = ["tool", "peers", "--json", sys.argv[2]]
open = lambda *args: (ROOT / "lock").open("a")
def local_config(cfg):
    assert "peers" not in cfg and "interfaces" not in cfg
    return cfg
def apply(cfg, stage, targets):
    assert cfg["nodes"] == "192.0.2.1,192.0.2.2,192.0.2.3" and not stage
main()
assert set(json.loads(JOINING.read_text())) == {"192.0.2.3"}
`
		command := exec.CommandContext(t.Context(), python, "-I", "-", t.TempDir(), payload)
		command.Stdin = strings.NewReader("__name__ = 'test_host'\n" + hostFirewall + check)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("embedded peers: %v: %s", err, output)
		}
	})
}

type firewallRouteSSH struct {
	fakeSSH
	targets []ports.SSHHost
}

func (s *firewallRouteSSH) Run(ctx context.Context, host ports.SSHHost, cmd string) ([]byte, error) {
	s.targets = append(s.targets, host)
	return s.fakeSSH.Run(ctx, host, cmd)
}

func TestWorkerRouteCheckedBeforeOVNCommit(t *testing.T) {
	source := ports.SSHHost{Alias: "first", User: "operator", Port: 2222, ProxyJump: "gateway", ExpectedHostKeySHA256: "first-only"}
	const nodes = `{"items":[{"metadata":{"name":"first","labels":{"node-role.kubernetes.io/control-plane":""}},"status":{"addresses":[{"type":"InternalIP","address":"10.1.0.1"}]}},{"metadata":{"name":"worker"},"status":{"addresses":[{"type":"InternalIP","address":"10.1.0.2"}]}}]}`
	ssh := &firewallRouteSSH{fakeSSH: fakeSSH{runs: map[string]string{"get nodes -o json": nodes, "sudo -n true": ""}, runErr: map[string]error{"sudo -n true": ErrInvalidOption}}}
	err := prepareJoin(t.Context(), ssh, source, "10.1.0.1", "10.1.0.3", true, map[string]string{"POD_CIDR": "10.100.0.0/16"}, joinPolicy{Host: true, OVN: true})
	want := ports.SSHHost{Hostname: "10.1.0.2", User: "operator", Port: 2222, ProxyJump: "gateway"}
	if err == nil || !strings.Contains(err.Error(), "--ssh-jump") || len(ssh.targets) != 2 || ssh.targets[0] != source || ssh.targets[1] != want || ssh.ranAny("upgrade --servers") {
		t.Fatalf("changed guards or used the wrong route: %v %v", err, ssh.targets)
	}
}

func TestFirewallInstallOrder(t *testing.T) {
	for role, body := range map[string][]byte{"server": installServerScript, "agent": installAgentScript} {
		script := string(body)
		installer := strings.Index(script, `sh "${KDC_RKE2_INSTALLER}"`)
		if strings.Count(script, hostFirewall) != 1 || strings.Index(script, hostFirewall) >= installer ||
			installer >= strings.Index(script, "systemctl start rke2-"+role+".service") {
			t.Fatalf("unprotected %s start", role)
		}
	}
	if strings.Contains(string(installServerScript), `if [[ -n "${KDC_OVN_GUARD_SERVERS`) {
		t.Fatal("optional OVN guard")
	}
}

func TestJoinPolicyInheritance(t *testing.T) {
	primary := ports.SSHHost{Alias: "first"}
	for _, tc := range []struct {
		name, response, mode, pods string
		wantError                  bool
	}{
		{"legacy", `{"settings":{"POD_CIDR":"10.12.0.0/16"}}`, "disabled", "10.12.0.0/16", false},
		{"custom", `{"host":true,"ovn":true,"settings":{"HOST_FIREWALL_MODE":"observe","POD_CIDR":"10.13.0.0/16","JOIN_CIDR":"172.23.0.0/22","HOST_FIREWALL_TRUSTED_CIDRS":"10.1.1.0/24","HOST_FIREWALL_PUBLIC_TCP":"8443"}}`, "observe", "10.13.0.0/16", false},
		{"missing system network", `{"host":true,"settings":{"HOST_FIREWALL_MODE":"enforce"}}`, "", "", true},
		{"unreadable", `{}`, "", "", true},
		{"bad prefix", `{"settings":{"POD_CIDR":"invalid"}}`, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ssh := &fakeSSH{runs: map[string]string{"KDC_JOIN_POLICY": tc.response}}
			env := map[string]string{}
			policy, err := resolveJoinPolicy(t.Context(), ssh, primary, env, nil)
			if (err != nil) != tc.wantError {
				t.Fatalf("got %v", err)
			}
			if tc.wantError {
				return
			}
			if env["HOST_FIREWALL_MODE"] != tc.mode || env["POD_CIDR"] != tc.pods {
				t.Fatal(env)
			}
			if tc.mode == "observe" && (env["JOIN_CIDR"] != "172.23.0.0/22" || env["HOST_FIREWALL_PUBLIC_TCP"] != "8443" || env["HOST_FIREWALL_TRUSTED_CIDRS"] != "10.1.1.0/24") {
				t.Fatal(env)
			}
			if tc.mode == "disabled" {
				ssh.runs["get nodes -o json"] = `{"items":[{"metadata":{"name":"first","labels":{"node-role.kubernetes.io/control-plane":""}},"status":{"addresses":[{"type":"InternalIP","address":"192.0.2.1"}]}}]}`
				if err := prepareJoin(t.Context(), ssh, primary, "192.0.2.1", "192.0.2.3", false, env, policy); err != nil || len(ssh.ranCmds) != 2 {
					t.Fatal("unexpected legacy peer SSH", err)
				}
			}
		})
	}
}

func TestJoinWithoutSource(t *testing.T) {
	env := map[string]string{}
	if _, err := resolveJoinPolicy(t.Context(), nil, ports.SSHHost{}, env, nil); err != nil || env["HOST_FIREWALL_MODE"] != "disabled" {
		t.Fatal(env, err)
	}
	env = map[string]string{"KDC_OVN_GUARD_NODES": "192.0.2.1,192.0.2.2"}
	if _, err := resolveJoinPolicy(t.Context(), nil, ports.SSHHost{}, env, nil); err != nil || env["HOST_FIREWALL_MODE"] != "" {
		t.Fatal("setup must keep installer default", env, err)
	}
}

func TestRemoveLegacyFirewall(t *testing.T) {
	var inv FirewallInventory
	if err := json.Unmarshal([]byte(`{"items":[{"metadata":{"name":"first","labels":{"node-role.kubernetes.io/control-plane":""}},"status":{"addresses":[{"type":"InternalIP","address":"192.0.2.1"}]}},{"metadata":{"name":"worker"},"status":{"addresses":[{"type":"InternalIP","address":"192.0.2.2"}]}},{"metadata":{"name":"departing"},"status":{"addresses":[{"type":"InternalIP","address":"192.0.2.3"}]}}]}`), &inv); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		data  string
		calls int
	}{
		{`{"settings":{}}`, 1},
		{`{"settings":{"POD_CIDR":"10.100.0.0/16"},"ovn":true}`, 2},
		{`{"settings":{"POD_CIDR":"10.100.0.0/16"},"ovn":true,"host":true}`, 4},
	} {
		ssh := &fakeSSH{runs: map[string]string{"KDC_JOIN_POLICY": tc.data}}
		if err := inv.Remove(t.Context(), ssh, ports.SSHHost{User: "operator"}, "departing"); err != nil || len(ssh.ranCmds) != tc.calls {
			t.Fatal(err, len(ssh.ranCmds))
		}
		if tc.calls == 4 && !strings.Contains(ssh.ranCmds[2], `"remove":["192.0.2.3"]`) {
			t.Fatal("missing removal")
		}
	}
}

func TestMixedGuardInventoryBeforeJoin(t *testing.T) {
	primary := ports.SSHHost{Alias: "first"}
	servers := `{"items":[{"metadata":{"name":"first","labels":{"node-role.kubernetes.io/control-plane":""}},"status":{"addresses":[{"type":"InternalIP","address":"192.0.2.1"}]}},{"metadata":{"name":"second","labels":{"node-role.kubernetes.io/control-plane":""}},"status":{"addresses":[{"type":"InternalIP","address":"192.0.2.2"}]}}]}`
	for _, ready := range []bool{false, true} {
		ssh := &fakeSSH{runs: map[string]string{"get nodes -o json": servers, "KDC_JOIN_POLICY": `{"settings":{"POD_CIDR":"10.50.0.0/16"},"ovn":true,"host":true,"preCNI":true}`, "cmp -s": ""}}
		if !ready {
			ssh.runErr = map[string]error{"cmp -s": ErrInvalidOption}
		}
		err := prepareJoin(t.Context(), ssh, primary, "192.0.2.1", "192.0.2.3", false, map[string]string{}, joinPolicy{})
		if !ready {
			if err == nil || !strings.Contains(err.Error(), "preauthorize") || len(ssh.ranCmds) != 3 {
				t.Fatal("failed preflight must precede all changes", err)
			}
		} else if err != nil || len(ssh.ranCmds) != 5 || !strings.Contains(ssh.ranCmds[2], "cmp -s") || !strings.Contains(ssh.ranCmds[4], "peers --json") {
			t.Fatal("preplanned mixed cluster", err)
		}
	}
}

func TestManagementAddressSelection(t *testing.T) {
	ssh := &fakeSSH{runs: map[string]string{
		"ip -4 route get 1.1.1.1":    "1.1.1.1 dev br-ext-cloud src 192.0.2.3",
		"ip -o -4 addr show":         "2: eth0 inet 10.77.0.10/24 scope global eth0\n3: br-ext-cloud inet 192.0.2.3/24 scope global br-ext-cloud\n4: docker0 inet 172.17.0.1/16 scope global docker0",
		"ip -4 route get 10.77.0.10": "10.77.0.10 dev eth1 src 10.77.0.11",
		"sudo -n awk":                "10.77.0.10\n",
	}}
	host := ports.SSHHost{Alias: "first"}
	if ip, err := detectForInstall(t.Context(), ssh, host, ""); err != nil || ip != "10.77.0.10" {
		t.Fatal(ip, err)
	}
	ssh.runs["ip -o -4 addr show"] += "\n5: eth2 inet 172.19.0.1/24 scope global eth2"
	if _, err := detectForInstall(t.Context(), ssh, host, ""); err == nil {
		t.Fatal("guessed a management address")
	}
	_, ip, err := ResolveJoinCredentials(t.Context(), ssh, host, "fixture", "", nil)
	if err != nil || ip != "10.77.0.10" {
		t.Fatal(ip, err)
	}
	if ip, err := detectForInstall(t.Context(), ssh, host, ip); err != nil || ip != "10.77.0.11" {
		t.Fatal(ip, err)
	}
}

func TestSequentialBootstrapAfterArchiveVerification(t *testing.T) {
	const policy = `{"settings":{"HOST_FIREWALL_MODE":"enforce","POD_CIDR":"10.100.0.0/16","JOIN_CIDR":"172.30.0.0/22"},"ovn":true,"host":true,"preCNI":true,"bootstrap":true}`
	const inventory = `{"items":[{"metadata":{"name":"first","labels":{"node-role.kubernetes.io/control-plane":""}},"status":{"addresses":[{"type":"InternalIP","address":"10.77.0.10"}]}}]}`
	for _, role := range []string{"agent", "server"} {
		for _, valid := range []bool{false, true} {
			ssh := &fakeSSH{runs: map[string]string{"KDC_JOIN_POLICY": policy, "get nodes -o json": inventory, "curl --fail": ""}}
			if !valid {
				ssh.runErr = map[string]error{"curl --fail": ErrInvalidOption}
			}
			source := ports.SSHHost{Alias: "first"}
			var err error
			if role == "agent" {
				o := joinOpts(ssh)
				o.WorkerIP, o.ControlPlane, o.UpdatePeers, o.CPHost, o.JoinToken = "10.77.0.11", source, true, "10.77.0.10", "fixture"
				err = JoinWorker(t.Context(), o)
			} else {
				o := baseOpts(ssh)
				o.NodeIP, o.JoinSource, o.JoinServer, o.JoinToken = "10.77.0.11", source, "10.77.0.10", "fixture"
				err = Install(t.Context(), o)
			}
			if !valid {
				if err == nil || !ssh.ranAny("curl --fail") || ssh.ranAny("bootstrap_main()") || ssh.ranAny("peers --json") {
					t.Fatalf("%s changed peer state before verification: %v", role, err)
				}
				continue
			}
			if err != nil {
				t.Fatal(role, err)
			}
			var calls []string
			for _, cmd := range ssh.ranCmds {
				switch {
				case strings.Contains(cmd, "curl --fail"):
					calls = append(calls, "verify")
				case strings.Contains(cmd, "--commit <<'KDC_OVN'"):
					calls = append(calls, "commit")
				case strings.Contains(cmd, "bootstrap_main()"):
					calls = append(calls, "check")
				case strings.Contains(cmd, "peers --json"):
					if !strings.Contains(cmd, `'{"add":["10.77.0.11"]}'`) {
						t.Fatal("invalid join payload")
					}
					calls = append(calls, "peers")
				}
			}
			if strings.Join(calls, ",") != "verify,check,commit,peers" {
				t.Fatal(role, calls)
			}
		}
	}
}

func TestForcePreservesAgentPolicies(t *testing.T) {
	ssh := joinSSH()
	ssh.runs["systemctl is-active rke2-agent"] = "active"
	o := joinOpts(ssh)
	o.Force, o.UpdatePeers = true, true
	if err := JoinWorker(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	if !ssh.ranAny("KDC_KEEP_HOST_POLICIES='true'") || ssh.ranAny("peers --json") || ssh.ranAny("KDC_JOIN_POLICY") {
		t.Fatal("agent re-enrolled instead of preserving policy")
	}
}
