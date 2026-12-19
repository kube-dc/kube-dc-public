package accept

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

// vpnCluster is a healthy cluster with the installer's VPN edge in the given
// state. An empty address is an EIp that has not been given one.
func vpnCluster(projectReady bool, network, address string) *fakeK8s {
	k := healthy()
	k.stage("kustomize.toolkit.fluxcd.io/v1/kustomizations",
		obj("flux-system", "platform", nil), obj("flux-system", "vpn-edge", nil), obj("flux-system", "vpn-edge-address", nil))
	k.stage("kube-dc.com/v1/projects",
		obj("acme", "edge", map[string]any{"status": map[string]any{"ready": true}}),
		obj("platform-vpn", "edge", map[string]any{"status": map[string]any{"ready": projectReady}}))
	status := map[string]any{}
	if address != "" {
		status["ipAddress"] = address
	}
	k.stage("kube-dc.com/v1/eips",
		obj("acme-edge", "vpn-shared", map[string]any{"spec": map[string]any{"externalNetworkType": "public"},
			"status": map[string]any{"ipAddress": "198.51.100.200"}}),
		obj("platform-vpn-edge", "vpn-shared", map[string]any{"spec": map[string]any{"externalNetworkType": network}, "status": status}))
	return k
}

// runVPN runs the acceptance with a resolver that answers the advertised host
// with answers (or lookupErr) and every other name with wildcard, the answer
// of the installation's wildcard record (nil: no such record).
func runVPN(t *testing.T, k *fakeK8s, answers []string, lookupErr error, wildcard ...string) Check {
	t.Helper()
	return find(t, runVPNReport(t, k, answers, lookupErr, wildcard...), "vpn/shared-address")
}

func runVPNReport(t *testing.T, k *fakeK8s, answers []string, lookupErr error, wildcard ...string) Report {
	t.Helper()
	advertised := k.cmData["VPN_ADVERTISED_HOST"]
	rep, err := Run(context.Background(), Options{K8s: k, Cluster: "dc1", Out: io.Discard,
		lookupHost: func(_ context.Context, host string) ([]string, error) {
			switch {
			case advertised == "":
				t.Errorf("looked up %q with no advertised host", host)
				return nil, errors.New("unexpected lookup")
			case host == advertised:
				return answers, lookupErr
			case host == "kube-dc-accept-no-such-name."+strings.SplitN(advertised, ".", 2)[1]:
				if len(wildcard) == 0 {
					return nil, errors.New("no such host")
				}
				return wildcard, nil
			}
			t.Errorf("looked up %q", host)
			return nil, errors.New("unexpected lookup")
		}})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestVPNSharedAddress(t *testing.T) {
	const address = "203.0.113.7"

	t.Run("an installation without --vpn is skipped and stays usable", func(t *testing.T) {
		k := healthy()
		// A tenant's own Project and EIp of the same names declare nothing.
		k.stage("kube-dc.com/v1/projects", obj("acme", "edge", map[string]any{"status": map[string]any{"ready": false}}))
		rep := runWith(t, k)
		c := find(t, rep, "vpn/shared-address")
		if c.Outcome != Skipped || c.Required || rep.State != StateUsable {
			t.Fatalf("want non-required SKIP on a usable cluster, got %s required=%v state=%s", c.Outcome, c.Required, rep.State)
		}
	})

	t.Run("address present, profiles carry it", func(t *testing.T) {
		c := runVPN(t, vpnCluster(true, "public", address), nil, errors.New("must not be asked"))
		if c.Outcome != Pass || !c.Required {
			t.Fatalf("want required PASS, got %s: %s", c.Outcome, c.Detail)
		}
		for _, want := range []string{address, "public network", "carry the address", "UDP 51820-52819"} {
			if !strings.Contains(c.Detail, want) {
				t.Errorf("detail lacks %q: %s", want, c.Detail)
			}
		}
	})

	t.Run("a private address says a firewall must forward the ports", func(t *testing.T) {
		c := runVPN(t, vpnCluster(true, "cloud", "100.65.0.9"), nil, nil)
		if c.Outcome != Pass || !strings.Contains(c.Detail, "private address") || !strings.Contains(c.Detail, "forward UDP") {
			t.Fatalf("want PASS naming the firewall, got %s: %s", c.Outcome, c.Detail)
		}
	})

	t.Run("the edge Project is missing", func(t *testing.T) {
		k := healthy()
		k.stage("kustomize.toolkit.fluxcd.io/v1/kustomizations", obj("flux-system", "vpn-edge", nil))
		// Only a tenant's Project of the same name exists.
		k.stage("kube-dc.com/v1/projects", obj("acme", "edge", map[string]any{"status": map[string]any{"ready": true}}))
		c := runVPN(t, k, nil, nil)
		if c.Outcome != Fail || !c.Required || !strings.Contains(c.Detail, "platform-vpn/edge does not exist") {
			t.Fatalf("want required FAIL, got %s: %s", c.Outcome, c.Detail)
		}
	})

	t.Run("the edge Project is not Ready", func(t *testing.T) {
		c := runVPN(t, vpnCluster(false, "public", address), nil, nil)
		if c.Outcome != Fail || !strings.Contains(c.Detail, "not Ready") || !strings.Contains(c.Fix, "get project edge") {
			t.Fatalf("want FAIL with the command, got %s: %s / %s", c.Outcome, c.Detail, c.Fix)
		}
	})

	t.Run("the EIp is missing", func(t *testing.T) {
		k := vpnCluster(true, "public", address)
		// Only a tenant's EIp of the same name is left.
		k.objects["kube-dc.com/v1/eips"] = k.objects["kube-dc.com/v1/eips"][:1]
		c := runVPN(t, k, nil, nil)
		if c.Outcome != Fail || !strings.Contains(c.Detail, "platform-vpn-edge/vpn-shared") || !strings.Contains(c.Detail, "does not exist") {
			t.Fatalf("want FAIL, got %s: %s", c.Outcome, c.Detail)
		}
	})

	t.Run("the EIp has no address", func(t *testing.T) {
		c := runVPN(t, vpnCluster(true, "public", ""), nil, nil)
		if c.Outcome != Fail || !strings.Contains(c.Detail, "no address yet") || !strings.Contains(c.Fix, "pool") {
			t.Fatalf("want FAIL naming the pool, got %s: %s / %s", c.Outcome, c.Detail, c.Fix)
		}
		// A Project is attached to the public network only while the pool
		// keeps an address in reserve; on the cloud network the edge is
		// attached already.
		if !strings.Contains(c.Fix, "two free addresses") {
			t.Errorf("fix must say the public pool needs two free addresses: %s", c.Fix)
		}
		if c := runVPN(t, vpnCluster(true, "cloud", ""), nil, nil); c.Outcome != Fail || strings.Contains(c.Fix, "two free addresses") {
			t.Errorf("cloud network: %s: %s", c.Outcome, c.Fix)
		}
		if rep := runWith(t, vpnCluster(true, "public", "")); rep.State == StateUsable {
			t.Fatal("an installation with --vpn and no shared address reported usable")
		}
	})

	t.Run("the advertised name resolves to the address", func(t *testing.T) {
		k := vpnCluster(true, "public", address)
		k.cmData = map[string]string{"VPN_ADVERTISED_HOST": "vpn.example.com"}
		c := runVPN(t, k, []string{address}, nil)
		if c.Outcome != Pass || !strings.Contains(c.Detail, "vpn.example.com, which resolves to it") {
			t.Fatalf("want PASS, got %s: %s", c.Outcome, c.Detail)
		}
	})

	// The wildcard record of the installation answers for every name under the
	// domain with the front door's address. A firewall that translates the
	// address gives the same picture, so the failure leaves the verdict alone.
	t.Run("the advertised name is answered by the wildcard record", func(t *testing.T) {
		k := vpnCluster(true, "public", address)
		k.cmData = map[string]string{"VPN_ADVERTISED_HOST": "vpn.example.com"}
		rep := runVPNReport(t, k, []string{"203.0.113.10"}, nil, "203.0.113.10")
		c := find(t, rep, "vpn/shared-address")
		if c.Outcome != Fail || c.Required {
			t.Fatalf("want a FAIL that leaves the verdict alone, got %s required=%v: %s", c.Outcome, c.Required, c.Detail)
		}
		if rep.State != StateUsable {
			t.Errorf("a name the check cannot judge changed the verdict to %s", rep.State)
		}
		for _, want := range []string{"resolves to 203.0.113.10", address, "wildcard record *.example.com", "kube-dc-accept-no-such-name.example.com", "firewall"} {
			if !strings.Contains(c.Detail, want) {
				t.Errorf("detail lacks %q: %s", want, c.Detail)
			}
		}
		if !strings.Contains(c.Fix, "A record vpn.example.com -> "+address) || !strings.Contains(c.Fix, "wildcard") {
			t.Errorf("fix must give the record and name the wildcard: %s", c.Fix)
		}
	})

	t.Run("the advertised name has its own record for another address", func(t *testing.T) {
		k := vpnCluster(true, "public", address)
		k.cmData = map[string]string{"VPN_ADVERTISED_HOST": "vpn.example.com"}
		c := runVPN(t, k, []string{"198.51.100.4"}, nil, "203.0.113.10")
		if c.Outcome != Fail || c.Required || strings.Contains(c.Detail, "wildcard") {
			t.Fatalf("want a FAIL without the wildcard, verdict alone, got %s required=%v: %s", c.Outcome, c.Required, c.Detail)
		}
		// No wildcard record at all.
		if c := runVPN(t, k, []string{"198.51.100.4"}, nil); c.Outcome != Fail || c.Required || strings.Contains(c.Detail, "wildcard") {
			t.Fatalf("no wildcard: got %s required=%v: %s", c.Outcome, c.Required, c.Detail)
		}
	})

	// Some devices would get the other answer. No firewall explains this.
	t.Run("the advertised name resolves to the address and another one", func(t *testing.T) {
		k := vpnCluster(true, "public", address)
		k.cmData = map[string]string{"VPN_ADVERTISED_HOST": "vpn.example.com"}
		for _, other := range []string{"203.0.113.10", "2001:db8::7"} {
			c := runVPN(t, k, []string{address, other}, nil)
			if c.Outcome != Fail || !c.Required {
				t.Fatalf("%s: want required FAIL, got %s required=%v: %s", other, c.Outcome, c.Required, c.Detail)
			}
			if !strings.Contains(c.Detail, other) || !strings.Contains(c.Fix, "remove every DNS answer") {
				t.Errorf("%s: detail and fix must name the extra answer: %s / %s", other, c.Detail, c.Fix)
			}
		}
	})

	t.Run("the advertised name does not resolve", func(t *testing.T) {
		k := vpnCluster(true, "public", address)
		k.cmData = map[string]string{"VPN_ADVERTISED_HOST": "vpn.example.com"}
		c := runVPN(t, k, nil, errors.New("no such host"))
		if c.Outcome != Fail || !c.Required || !strings.Contains(c.Detail, "does not resolve") {
			t.Fatalf("want required FAIL, got %s: %s", c.Outcome, c.Detail)
		}
		// No firewall makes a name without an answer right.
		if !strings.HasPrefix(c.Fix, "add one A record vpn.example.com -> "+address) {
			t.Errorf("fix must start with the record: %s", c.Fix)
		}
	})

	// An edit of the key after the EIp exists: the EIp refuses the change, so
	// the address stays on the old network.
	t.Run("the address is on another network than the configuration says", func(t *testing.T) {
		k := vpnCluster(true, "cloud", "100.65.0.9")
		k.cmData = map[string]string{"VPN_SHARED_NETWORK_TYPE": "public"}
		c := runVPN(t, k, nil, errors.New("must not be asked"))
		if c.Outcome != Fail || !c.Required {
			t.Fatalf("want required FAIL, got %s required=%v: %s", c.Outcome, c.Required, c.Detail)
		}
		for _, want := range []string{"VPN_SHARED_NETWORK_TYPE=public", "on the cloud network", "cannot change"} {
			if !strings.Contains(c.Detail, want) {
				t.Errorf("detail lacks %q: %s", want, c.Detail)
			}
		}
		for _, want := range []string{"VPN_SHARED_NETWORK_TYPE=cloud", "delete eip vpn-shared", "issued again"} {
			if !strings.Contains(c.Fix, want) {
				t.Errorf("fix lacks %q: %s", want, c.Fix)
			}
		}
		// The same value, and a ConfigMap without the key, say nothing.
		k.cmData = map[string]string{"VPN_SHARED_NETWORK_TYPE": "cloud"}
		if c := runVPN(t, k, nil, nil); c.Outcome != Pass {
			t.Fatalf("matching network: %s: %s", c.Outcome, c.Detail)
		}
	})

	t.Run("an advertised address is not looked up", func(t *testing.T) {
		k := vpnCluster(true, "cloud", "100.65.0.9")
		k.cmData = map[string]string{"VPN_ADVERTISED_HOST": "198.51.100.4"}
		c := runVPN(t, k, nil, errors.New("must not be asked"))
		if c.Outcome != Pass || !strings.Contains(c.Detail, "carry 198.51.100.4") {
			t.Fatalf("want PASS, got %s: %s", c.Outcome, c.Detail)
		}
	})

	// Behind a forwarding firewall the name is the firewall's.
	t.Run("a private address with a name passes on any answer", func(t *testing.T) {
		k := vpnCluster(true, "cloud", "100.65.0.9")
		k.cmData = map[string]string{"VPN_ADVERTISED_HOST": "vpn.example.com"}
		c := runVPN(t, k, []string{"198.51.100.4"}, nil, "203.0.113.10")
		if c.Outcome != Pass || !strings.Contains(c.Detail, "vpn.example.com (198.51.100.4), not checked against the address") {
			t.Fatalf("want PASS that says the name was not checked, got %s: %s", c.Outcome, c.Detail)
		}
		if strings.Contains(c.Detail, "wildcard") {
			t.Errorf("a name with its own record was blamed on the wildcard: %s", c.Detail)
		}
		// One firewall address may serve the front door and the VPN ports, so
		// a wildcard answer passes, and the detail says what it is.
		c = runVPN(t, k, []string{"203.0.113.10"}, nil, "203.0.113.10")
		if c.Outcome != Pass || !strings.Contains(c.Detail, "wildcard record *.example.com") {
			t.Fatalf("want PASS naming the wildcard, got %s: %s", c.Outcome, c.Detail)
		}
		if c := runVPN(t, k, nil, errors.New("no such host")); c.Outcome != Fail || !strings.Contains(c.Fix, "firewall") {
			t.Fatalf("an unresolvable name behind a firewall: %s: %s / %s", c.Outcome, c.Detail, c.Fix)
		}
	})
}
