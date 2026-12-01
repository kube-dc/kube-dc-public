package openbao

import (
	"context"
	"net"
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

// OpenBao applies the single most specific matching rule, so the new exact
// paths could take capabilities away from the PKI, Transit and database
// globs. With a local bao binary, check the effective capabilities in a real
// namespace. Skips without one.
func TestEmbeddedHCL_ManagedVMSSHGrantsKeepOtherEnginesUnchanged(t *testing.T) {
	bao, err := exec.LookPath("bao")
	if err != nil {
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
}
