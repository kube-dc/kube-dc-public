package rke2

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestEmbeddedInstaller_LoopbackMetrics keeps the control-plane metrics ports of
// a new cluster off the network, in both config templates.
func TestEmbeddedInstaller_LoopbackMetrics(t *testing.T) {
	script := string(installServerScript)
	for _, bad := range []string{"0.0.0.0:2381", "bind-address=0.0.0.0", "authorization-always-allow-paths=/metrics", "\ndebug: true"} {
		if strings.Contains(script, bad) {
			t.Errorf("installer writes %q", bad)
		}
	}
	if n := strings.Count(script, "\n${AGENT_TOKEN_LINE}\n"); n != 2 {
		t.Errorf("found %d config templates with the agent token, want 2", n)
	}
	if strings.Contains(script, "cat /var/lib/rancher/rke2/server/node-token") {
		t.Error("installer prints the node token")
	}
}

// TestEmbeddedInstaller_AgentToken runs the block that chooses the worker token.
func TestEmbeddedInstaller_AgentToken(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	script := string(installServerScript)
	start := strings.Index(script, "token_secret() {")
	end := strings.Index(script, "# Generate config.yaml")
	if start < 0 || end < start {
		t.Fatal("the agent token block was not found")
	}
	random := regexp.MustCompile(`^agent-token: "[0-9a-f]{64}"$`)
	exact := func(s string) *regexp.Regexp { return regexp.MustCompile("^" + regexp.QuoteMeta(s) + "$") }
	for name, tc := range map[string]struct {
		config, join, agent string
		initialised         bool
		want                *regexp.Regexp // nil: the installer must stop
	}{
		"first server":                {want: random},
		"rerun keeps the value":       {config: "agent-token: \"kept\"\n", initialised: true, want: exact(`agent-token: "kept"`)},
		"rerun, plain with a comment": {config: "agent-token: kept # workers\n", initialised: true, want: exact(`agent-token: "kept"`)},
		"rerun, quoted, comment":      {config: "agent-token: 'kept'  # workers\n", initialised: true, want: exact(`agent-token: "kept"`)},
		"rerun, unknown form":         {config: "agent-token: >-\n  kept\n", initialised: true},
		"rerun, token file":           {config: "agent-token-file: /root/t\n", initialised: true},
		"rerun, quoted key":           {config: "\"agent-token\": \"kept\"\n", initialised: true},
		"rerun, base64 value":         {config: "agent-token: \"a+b/c==\"\n", initialised: true, want: exact(`agent-token: "a+b/c=="`)},
		"rerun, slash first":          {config: "agent-token: \"/b+c==\"\n", initialised: true, want: exact(`agent-token: "/b+c=="`)},
		"rerun, underscore first":     {config: "agent-token: \"_w8r\"\n", initialised: true, want: exact(`agent-token: "_w8r"`)},
		"rerun, dash first":           {config: "agent-token: \"-w8r\"\n", initialised: true, want: exact(`agent-token: "-w8r"`)},
		"rerun, flow mapping":         {config: "{\"agent-token\": \"kept\"}\n", initialised: true},
		"rerun, only a comment":       {config: "# agent-token: old\ncni: none\n", initialised: true, want: exact("")},
		"join, empty secret":          {join: "K10a::server:s", agent: "K10a::node:"},
		"existing cluster without":    {config: "cni: none\n", initialised: true, want: exact("")},
		"join with one":               {join: "K10a::server:s", agent: "K10a::node:cafe", want: exact(`agent-token: "cafe"`)},
		"join, bare secret":           {join: "K10a::server:s", agent: "cafe", want: exact(`agent-token: "cafe"`)},
		"join without one":            {join: "K10a::server:s", agent: "K10a::server:s", want: exact("")},
		"join replaces a wrong value": {config: "agent-token: wrong\n", join: "t", agent: "cafe", want: exact(`agent-token: "cafe"`)},
		"value that would break YAML": {join: "t", agent: `a"b`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			token := filepath.Join(dir, "token")
			config := filepath.Join(dir, "config.yaml")
			if tc.config != "" {
				if err := os.WriteFile(config, []byte(tc.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tc.initialised {
				if err := os.WriteFile(token, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			block := strings.ReplaceAll(script[start:end], "/var/lib/rancher/rke2/server/token", token)
			cmd := exec.Command(bash, "-c", "set -euo pipefail\nlog_error() { :; }\n"+block+"\nprintf %s \"${AGENT_TOKEN_LINE}\"")
			cmd.Env = append(os.Environ(), "RANCHER_DIR="+dir, "JOIN_TOKEN="+tc.join, "JOIN_AGENT_TOKEN="+tc.agent)
			out, err := cmd.Output()
			if tc.want == nil {
				if err == nil {
					t.Fatalf("accepted: %q", out)
				}
				return
			}
			if err != nil || !tc.want.Match(out) {
				t.Fatalf("got %q, %v; want %s", out, err, tc.want)
			}
			info, err := os.Stat(config)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("config.yaml is not private: %v, %v", info, err)
			}
		})
	}
}

// TestEmbeddedInstallers_TokenFile runs the lines that read the arguments.
func TestEmbeddedInstallers_TokenFile(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	server, agent := string(installServerScript), string(installAgentScript)
	cut := func(script, from, to string) string {
		start := strings.Index(script, from)
		if start < 0 {
			t.Fatalf("%q not found", from)
		}
		end := strings.Index(script[start:], to)
		if end < 0 {
			t.Fatalf("%q not found", to)
		}
		return script[start : start+end]
	}
	serverArgs := cut(server, "JOIN_TOKEN=\"${1:-}\"\n", "CP_PORT=") + "\nprintf '%s|%s|%s' \"$JOIN_TOKEN\" \"$JOIN_SERVER\" \"$JOIN_AGENT_TOKEN\""
	agentArgs := cut(agent, "SERVER_TOKEN=\"$1\"\n", "CP_HOST=") + "\nprintf '%s' \"$SERVER_TOKEN\""
	for name, tc := range map[string]struct {
		script, file string
		args         []string
		want         string // empty: the installer must stop
	}{
		"server, file":             {script: serverArgs, file: "tok\nagent\n", args: []string{"@", "192.0.2.1"}, want: "tok|192.0.2.1|agent"},
		"server, arguments":        {script: serverArgs, args: []string{"tok", "192.0.2.1", "agent"}, want: "tok|192.0.2.1|agent"},
		"server, no agent token":   {script: serverArgs, args: []string{"tok", "192.0.2.1"}},
		"server, file with one":    {script: serverArgs, file: "tok\n", args: []string{"@", "192.0.2.1"}},
		"first server":             {script: serverArgs, want: "||"},
		"server, empty token line": {script: serverArgs, file: "\nagent\n", args: []string{"@", "192.0.2.1"}},
		"server, no address":       {script: serverArgs, file: "tok\nagent\n", args: []string{"@"}},
		"worker, file":             {script: agentArgs, file: "tok\n", args: []string{"@"}, want: "tok"},
		"worker, argument":         {script: agentArgs, args: []string{"tok"}, want: "tok"},
		"worker, empty file":       {script: agentArgs, file: "\n", args: []string{"@"}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "join")
			args := append([]string(nil), tc.args...)
			if tc.file != "" {
				if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
					t.Fatal(err)
				}
				args[0] = "@" + path
			}
			out, err := exec.Command(bash, append([]string{"-c", "set -euo pipefail\nlog_error() { :; }\n" + tc.script, "x"}, args...)...).Output()
			if tc.want == "" {
				if err == nil {
					t.Fatalf("accepted: %q", out)
				}
				return
			}
			if err != nil || string(out) != tc.want {
				t.Fatalf("got %q, %v; want %q", out, err, tc.want)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Error("the token file was not deleted")
			}
		})
	}
}
