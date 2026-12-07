package main

import (
	"bytes"
	"strings"
	"testing"
)

// `bootstrap keycloak managed-ssh` is removed. A script that still calls it
// must fail, not get the group's help with exit 0 and carry on.
func TestBootstrapKeycloakRefusesARemovedSubcommand(t *testing.T) {
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"bootstrap", "keycloak", "managed-ssh", "demo"})
	err := root.Execute()
	if err == nil || !strings.Contains(err.Error(), `unknown command "managed-ssh"`) {
		t.Fatalf("removed subcommand: err %v, output %q", err, out.String())
	}

	root = newRootCmd()
	out.Reset()
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"bootstrap", "keycloak"})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), "init") || strings.Contains(out.String(), "managed-ssh") {
		t.Fatalf("group help: err %v, output %q", err, out.String())
	}
}
