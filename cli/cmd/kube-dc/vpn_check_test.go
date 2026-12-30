package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/vpn/check"
	"github.com/shalb/kube-dc/cli/internal/vpn/connect"
)

// Without a sign-in there is a whole report all the same.
func TestVPNCheckSignedOut(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("KUBECONFIG", home+"/none")
	out, _, code := runSession(t, nil, "vpn", "check", "-o", "json")
	var r check.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil || code != 1 {
		t.Fatalf("exit %d, %v, output %q", code, err, out)
	}
	if r.Kind != check.Kind || r.OK || r.Connected || len(r.Checks) != 8 || r.Checks[1].Code != connect.CodeSignIn {
		t.Fatalf("got %+v", r)
	}
	text, _, code := runSession(t, nil, "vpn", "check")
	if code != 1 || !strings.Contains(text, "PROBLEM  There is no valid sign-in") {
		t.Fatalf("exit %d, output %q", code, text)
	}
}

func TestVPNCheckFlags(t *testing.T) {
	for name, args := range map[string][]string{
		"empty server and realm": {"--server=", "--realm="},
		"yaml":                   {"-o", "yaml"},
		"two gateways":           {"a", "b"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			if out, _, code := runSession(t, nil, append([]string{"vpn", "check"}, args...)...); code == 0 || strings.Contains(out, "PROBLEM") {
				t.Fatalf("exit %d, output %q", code, out)
			}
		})
	}
}
