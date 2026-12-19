package openbao

import (
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Generation 7: the manager configures a pilot Organization's managed VM SSH
// engines (internal/organization/res_openbao_vmssh.go). Signing stays with
// the backend's own role.
func TestEmbeddedHCL_GrantsManagedVMSSHEngines(t *testing.T) {
	if PolicyGeneration < 7 {
		t.Fatalf("PolicyGeneration %d: the VM SSH grants need generation 7", PolicyGeneration)
	}
	for _, want := range []string{
		`path "+/+/config"                  { capabilities = ["create","read","update"] }`,
		`path "+/+/config/ca"               { capabilities = ["create","read","update"] }`,
		`path "+/+/roles/managed-user"      { capabilities = ["create","update"] }`,
		`path "auth/+/config"               { capabilities = ["deny"] }`,
		`path "auth/+/roles/*"              { capabilities = ["deny"] }`,
		`path "sys/+/config"                { capabilities = ["deny"] }`,
	} {
		if !strings.Contains(ManagerPolicyHCL, want) {
			t.Errorf("ManagerPolicyHCL missing %s", want)
		}
	}
	for _, line := range strings.Split(ManagerPolicyHCL, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "path ") && strings.Contains(line, "kube-dc-ssh") {
			t.Errorf("a VM SSH mount is named in a rule; the mount segment must stay +: %s", line)
		}
		if strings.HasPrefix(strings.TrimSpace(line), "path ") && strings.Contains(line, "/sign/") {
			t.Errorf("the manager policy must not grant signing: %s", line)
		}
	}
}

// Generation 8: the manager provisions each Organization's VPN CA under a
// mount it names, so the grant cannot reach the SSH CA's roles and issue
// paths, which have the same shape.
func TestEmbeddedHCL_GrantsTheVPNCAOnItsNamedMount(t *testing.T) {
	if PolicyGeneration < 8 {
		t.Fatalf("PolicyGeneration %d: the VPN CA grants need generation 8", PolicyGeneration)
	}
	for _, want := range []string{
		`path "+/kube-dc-vpn-ca/root/generate/internal" { capabilities = ["create","update"] }`,
		`path "+/kube-dc-vpn-ca/roles/device"           { capabilities = ["create","update"] }`,
		`path "+/kube-dc-vpn-ca/roles/server"           { capabilities = ["create","update"] }`,
		`path "+/kube-dc-vpn-ca/issue/server"           { capabilities = ["create","update"] }`,
		`path "+/kube-dc-vpn-ca/config/ca"              { capabilities = ["deny"] }`,
	} {
		if !strings.Contains(ManagerPolicyHCL, want) {
			t.Errorf("ManagerPolicyHCL missing %s", want)
		}
	}
	for _, line := range strings.Split(ManagerPolicyHCL, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "path ") && (strings.Contains(l, "/issue/") || strings.Contains(l, "/root/generate/")) &&
			!strings.HasPrefix(l, `path "+/kube-dc-vpn-ca/`) && !strings.HasPrefix(l, `path "pki_platform_root/`) {
			t.Errorf("issue and root generation are granted on the VPN CA mount only: %s", line)
		}
	}
}

// OpenBao applies the single most specific matching rule, so the new exact
// paths could take capabilities away from the PKI, Transit and database
// globs. With a local bao binary, check the effective capabilities in a real
// namespace. Skips without one, unless KUBE_DC_REQUIRE_BAO=1 (make
// test-openbao-policy), which fails instead.
func TestEmbeddedHCL_ManagedVMSSHGrantsKeepOtherEnginesUnchanged(t *testing.T) {
	bao, err := exec.LookPath("bao")
	if err != nil {
		if os.Getenv("KUBE_DC_REQUIRE_BAO") == "1" {
			t.Fatal("bao not in PATH; this check must not be skipped")
		}
		t.Skip("bao not in PATH")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	server := exec.CommandContext(ctx, bao, "server", "-dev", "-dev-root-token-id=root", "-dev-listen-address="+addr)
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Process.Kill(); _ = server.Wait() })
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, bao, args...)
		cmd.Env = []string{"BAO_ADDR=http://" + addr, "BAO_TOKEN=root", "HOME=" + t.TempDir()}
		cmd.Stdin = strings.NewReader(ManagerPolicyHCL)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	for i := 0; ; i++ {
		if _, err := run("status"); err == nil {
			break
		}
		if i == 100 {
			t.Fatal("bao dev server did not start")
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, args := range [][]string{{"namespace", "create", "org-a"}, {"policy", "write", "mgr", "-"}} {
		if out, err := run(args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	token, err := run("token", "create", "-policy=mgr", "-field=token")
	if err != nil {
		t.Fatal(err)
	}
	full := "create, delete, list, read, update"
	for path, want := range map[string]string{
		"org-a/kube-dc-ssh-keys-u1/config":           "create, read, update",
		"org-a/kube-dc-ssh-ca-u1/config/ca":          "create, read, update",
		"org-a/kube-dc-ssh-ca-u1/roles/managed-user": "create, update",
		"org-a/database/roles/managed-user":          "create, delete, read, update",
		// Generation 8: the Organization VPN CA, a named mount. The manager
		// issues server certificates and never signs device requests; no
		// other engine gains anything, in particular not the SSH CA.
		"org-a/kube-dc-vpn-ca/root/generate/internal":   "create, update",
		"org-a/kube-dc-vpn-ca/roles/device":             "create, update",
		"org-a/kube-dc-vpn-ca/roles/server":             "create, update",
		"org-a/kube-dc-vpn-ca/issue/server":             "create, update",
		"org-a/kube-dc-vpn-ca/sign/device":              "deny",
		"org-a/kube-dc-vpn-ca/issue/device":             "deny",
		"org-a/kube-dc-vpn-ca/config/ca":                "deny",
		"org-a/sys/mounts/kube-dc-vpn-ca":               "create, delete, list, read, sudo, update",
		"org-a/sys/policies/acl/vpn-device-signer-u1":   full,
		"org-a/auth/k8s-host/role/vpn-device-signer-u1": full,
		"org-a/kube-dc-ssh-ca-u1/roles/server":          "deny",
		"org-a/kube-dc-ssh-ca-u1/issue/server":          "deny",
		"org-a/kube-dc-ssh-ca-u1/issue/managed-user":    "deny",
		"org-a/kube-dc-vpn-ca-u1/roles/server":          "deny",
		"org-a/database-p1/roles/server":                "deny",
		"org-a/sys/roles/server":                        "deny",
		"org-a/identity/roles/server":                   "deny",
		"org-a/pki_int/roles/server":                    full,
		"org-a/pki_int/root/generate/internal":          full,
		"pki_platform_root/root/generate/internal":      full,
		// Root namespace: the +/+/... rules must not reach auth, sys or
		// identity configuration, nor define token roles.
		"auth/k8s-host/config":                            "deny",
		"auth/k8s-host/config/ca":                         "deny",
		"auth/token/roles/managed-user":                   "deny",
		"auth/token/roles/kube-dc-svc-a":                  "deny",
		"sys/quotas/config":                               "deny",
		"sys/quotas/roles/managed-user":                   "deny",
		"identity/oidc/roles/managed-user":                "deny",
		"org-a/sys/config/ca":                             "deny",
		"org-a/identity/roles/managed-user":               "deny",
		"org-a/database/config/ca":                        "deny",
		"org-a/transit/config/ca":                         "create, delete, list, read, update",
		"identity/oidc/config":                            "deny",
		"identity/oidc/config/ca":                         "deny",
		"sys/namespaces/config":                           "create, delete, list, read, update",
		"pki_platform_root/config/ca":                     "create, delete, list, read, update",
		"auth/token/lookup-self":                          "read",
		"org-a/auth/k8s-host/config":                      "create, read, update",
		"org-a/auth/k8s-host/role/vm-ssh-key-registry-u1": full,
		"org-a/kube-dc-ssh-ca-u1/sign/managed-user":       "deny",
		"org-a/kube-dc-ssh-keys-u1/data/fingerprints/x":   full,
		"org-a/pki_int/config":                            full,
		"org-a/pki_int/config/ca":                         full,
		"org-a/pki_int/roles/managed-user":                full,
		"org-a/transit/config":                            full,
		"org-a/database/config":                           "deny",
		"org-a/database/roles/r":                          "create, delete, read, update",
		"org-a/kv-x/data/kube-dc-svc-a":                   "deny",
	} {
		got, err := run("token", "capabilities", token, path)
		if err != nil || got != want {
			t.Errorf("%s: capabilities %q, want %q (%v)", path, got, want, err)
		}
	}

	// The VPN CA end to end with the manager's token in the Organization's
	// namespace, as internal/openbao/vpn_ca.go calls it: everything it needs
	// succeeds, signing a device request and minting SSH certificates do not.
	asManager := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, bao, args...)
		cmd.Env = []string{"BAO_ADDR=http://" + addr, "BAO_TOKEN=" + token, "BAO_NAMESPACE=org-a", "HOME=" + t.TempDir()}
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	for _, step := range [][]string{
		{"secrets", "enable", "-path=kube-dc-vpn-ca", "pki"},
		{"secrets", "tune", "-max-lease-ttl=87600h", "kube-dc-vpn-ca"},
		{"write", "kube-dc-vpn-ca/root/generate/internal", "common_name=Kube-DC VPN CA u1", "key_type=ec", "key_bits=256", "ttl=87600h"},
		{"write", "kube-dc-vpn-ca/roles/device", "allow_any_name=true", "client_flag=true", "server_flag=false", "key_type=any", "no_store=true"},
		{"write", "kube-dc-vpn-ca/roles/server", "allow_any_name=true", "client_flag=false", "server_flag=true", "key_type=ec", "key_bits=256"},
		{"write", "kube-dc-vpn-ca/issue/server", "common_name=vg-0123456789abcdef0123", "ttl=24h"},
		{"read", "kube-dc-vpn-ca/cert/ca"},
		{"secrets", "enable", "-path=kube-dc-ssh-ca-u1", "ssh"},
	} {
		if out, err := asManager(step...); err != nil {
			t.Fatalf("manager %v: %v\n%s", step, err, out)
		}
	}
	for _, step := range [][]string{
		{"write", "kube-dc-vpn-ca/sign/device", "common_name=dev-1", "csr=x"},
		{"write", "kube-dc-vpn-ca/issue/device", "common_name=dev-1"},
		{"write", "kube-dc-vpn-ca/intermediate/generate/internal", "common_name=x"},
		{"write", "kube-dc-vpn-ca/config/ca", "pem_bundle=x"},
		{"write", "kube-dc-ssh-ca-u1/roles/server", "key_type=ca", "allow_user_certificates=true", "allowed_users=*"},
		{"write", "kube-dc-ssh-ca-u1/issue/server", "valid_principals=root"},
	} {
		if out, err := asManager(step...); err == nil || !strings.Contains(out, "permission denied") {
			t.Errorf("manager %v was not refused: %v\n%s", step, err, out)
		}
	}
}
