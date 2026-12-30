package clusterinit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/adapters/script"
)

// This acceptance test runs the verified Starter's scaffold scripts. Only
// select a trusted, digest-verified export. No kubeconfig or remote is used.
func TestFreshSecurityStarter(t *testing.T) {
	source := os.Getenv("KDC_SECURITY_ACCEPTANCE_DIR")
	if source == "" {
		t.Skip("set KDC_SECURITY_ACCEPTANCE_DIR to the verified security Starter")
	}
	if err := verifyStarterManifest(source); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("KDC_OVN_ISSUER_RECIPIENT", "")
	t.Setenv("SOPS_AGE_KEY", "")
	repo := filepath.Join(dir, "repo")
	run := func(argv ...string) string {
		t.Helper()
		c := exec.CommandContext(t.Context(), argv[0], argv[1:]...)
		out, err := c.Output()
		if err != nil {
			t.Fatalf("%s failed: %v", argv[0], err)
		}
		return strings.TrimSpace(string(out))
	}
	run("cp", "-a", source, repo)
	run("git", "-C", repo, "init", "-q")
	run("git", "-C", repo, "add", "-f", ".")
	run("git", "-C", repo, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "-c", "commit.gpgsign=false", "commit", "-qm", "Candidate fixture")
	key := filepath.Join(dir, "age.key")
	run("age-keygen", "-o", key)
	pub := run("age-keygen", "-y", key)
	if err := os.WriteFile(filepath.Join(repo, ".sops.yaml"), []byte(strings.Replace(StarterSOPSConfig, "age: ''", "age: '"+pub+"'", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOPS_AGE_KEY_FILE", key)
	t.Setenv("KUBECONFIG", filepath.Join(dir, "empty"))
	err := Scaffold(t.Context(), ScaffoldOptions{
		Plan: &Plan{ClusterName: "east1", Domain: "kdc.east1.example.com", Preset: PresetCloudPublicVLAN, Mode: ModeInstall,
			InstallationKind: "kube-dc", ManagedServicesMode: "on", ManagerNodes: 1, ServicesDatabaseClass: "ceph-block", ServicesStorageBudget: "100Gi", ServicesEgressProbeURLs: DefaultServicesEgressProbeURLs, IngressAddressLayer: "metallb-l2"},
		FleetRepo: repo, NodeExternalIP: "203.0.113.52", PublicEndpointIP: "203.0.113.52", KubeconfigPath: filepath.Join(dir, "empty"),
		Sets: map[string]string{
			"EXT_NET_VLAN_ID": "1103", "EXT_NET_INTERFACE": "bond0", "EXT_PUBLIC_VLAN_ID": "1100", "EXT_PUBLIC_CIDR": "203.0.113.48/29", "EXT_PUBLIC_GATEWAY": "203.0.113.49",
			"EXT_PUBLIC_EXCLUDE_IPS_1": "203.0.113.49", "EXT_PUBLIC_EXCLUDE_IPS_2": "203.0.113.50", "KUBE_OVN_MASTER_NODES": "192.0.2.11", "KUBE_OVN_GW_NODES": "host6-a", "METALLB_FLOATING_IP": "100.65.0.20", "METALLB_INTERFACE": "br-ext-cloud"},
		Runner: script.New(repo, "", nil)})
	if err != nil {
		t.Fatalf("Scaffold: %v", err)
	}
	if cfg, err := os.ReadFile(filepath.Join(repo, "clusters/east1/cluster-config.env")); err != nil || !strings.Contains(string(cfg), "HOST_FIREWALL_MODE=enforce\n") {
		t.Fatal("starter did not select host enforcement")
	}
	if _, err := os.Stat(filepath.Join(repo, "clusters/east1/host-firewall.yaml")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"native", "manager"} {
		p := filepath.Join(repo, "clusters/east1/ovn-"+id+".enc.yaml")
		if err := verifySOPSEncrypted(p); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(run("sops", "-d", p), "PRIVATE KEY") {
			t.Fatal("identity missing")
		}
	}

	issuer := filepath.Join(repo, "clusters/east1/ovn-issuer.offline.yaml")
	if err := verifySOPSEncrypted(issuer); err != nil {
		t.Fatal(err)
	}
	if err := exec.CommandContext(t.Context(), "sops", "-d", issuer).Run(); err == nil {
		t.Fatal("Fleet decrypted the offline issuer")
	}
	keys, err := filepath.Glob(filepath.Join(dir, "kube-dc", "ovn-issuer", "*.agekey"))
	if err != nil || len(keys) != 1 {
		t.Fatal("expected one independent issuer key")
	}
	t.Setenv("SOPS_AGE_KEY_FILE", keys[0])
	if !strings.Contains(run("sops", "-d", issuer), "PRIVATE KEY") {
		t.Fatal("issuer is not recoverable")
	}
	run("git", "-C", repo, "add", "clusters/east1")
	tree := func(p string) ([]byte, bool, error) {
		b, err := exec.CommandContext(t.Context(), "git", "-C", repo, "show", ":"+p).Output()
		return b, err == nil, nil
	}
	if err := overlayTreeCheck("east1", tree); err != nil {
		t.Fatal(err)
	}
	run("git", "-C", repo, "rm", "-q", "--cached", "clusters/east1/ovn-issuer.offline.yaml")
	if err := overlayTreeCheck("east1", tree); err == nil {
		t.Fatal("ignored issuer passed the commit check")
	}
}
