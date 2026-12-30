package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/vpn/connect"
)

func sessionAccount(t *testing.T, args ...string) (vpnAccount, error) {
	t.Helper()
	var f sessionFlags
	cmd := &cobra.Command{Use: "connect"}
	f.registerOptional(cmd)
	if err := cmd.ParseFlags(append([]string{"--server", cmdSessServer, "--realm", "acme"}, args...)); err != nil {
		t.Fatal(err)
	}
	return vpnSessionAccount(cmd, f)
}

func wantSignIn(t *testing.T, err error) {
	t.Helper()
	var e *connect.Error
	if !errors.As(err, &e) || e.Code != connect.CodeSignIn {
		t.Fatalf("got %v, want %s", err, connect.CodeSignIn)
	}
}

// Kube-DC Desktop names one stored sign-in: the connection uses its token,
// renews it, and never moves to the sign-in of a later login.
func TestVPNConnectWithASession(t *testing.T) {
	s, mgr := newCmdSession(t, 10*time.Second)
	account, err := sessionAccount(t, "--ca-cert-sha256", s.ca.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if account.organization != "acme" || account.server != cmdSessServer {
		t.Fatalf("got %+v", account)
	}
	c, err := account.client(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "https://backend.example.test" || c.AccessToken == "" || s.count() != 1 {
		t.Fatalf("%s, %d renewals", c.BaseURL, s.count())
	}
	if _, err := account.client(t.Context()); err != nil || s.count() != 1 {
		t.Fatalf("a valid token is used again: %v, %d renewals", err, s.count())
	}

	creds, err := mgr.LoadForRealm(cmdSessServer, "acme")
	if err != nil {
		t.Fatal(err)
	}
	creds.Generation = config.NewGeneration()
	if err := mgr.Save(creds); err != nil {
		t.Fatal(err)
	}
	_, err = account.client(t.Context())
	wantSignIn(t, err)
}

func TestVPNConnectRefusesASessionItWasNotGiven(t *testing.T) {
	newCmdSession(t, time.Hour)
	// The stored CA was not approved.
	account, err := sessionAccount(t)
	if err != nil {
		t.Fatal(err)
	}
	_, err = account.client(t.Context())
	wantSignIn(t, err)
	// Another login than the caller's.
	if account, err = sessionAccount(t, "--expect-generation", "other"); err != nil {
		t.Fatal(err)
	}
	_, err = account.client(t.Context())
	wantSignIn(t, err)
}

// The gateways of a named sign-in never come from the current context's.
func TestVPNGatewaysFlags(t *testing.T) {
	newCmdSession(t, time.Hour)
	for name, args := range map[string][]string{
		"server alone":     {"--server", cmdSessServer},
		"both empty":       {"--server=", "--realm="},
		"generation alone": {"--expect-generation", "g"},
		"an empty CA":      {"--ca-cert-sha256="},
		"org and realm":    {"--server", cmdSessServer, "--realm", "acme", "--org", "other"},
		"another login":    {"--server", cmdSessServer, "--realm", "acme", "--expect-generation", "other"},
	} {
		t.Run(name, func(t *testing.T) {
			before := vpnClient
			defer func() { vpnClient = before }()
			vpnClient = func() (*backend.Client, error) {
				t.Error("the current context's sign-in was asked for")
				return nil, errors.New("no")
			}
			out, _, code := runSession(t, nil, append([]string{"vpn", "gateways", "-o", "json"}, args...)...)
			if code == 0 || out != "" {
				t.Fatalf("exit %d, output %q", code, out)
			}
		})
	}
}

func TestVPNConnectFlags(t *testing.T) {
	for name, args := range map[string][]string{
		"server alone":     {"--server", cmdSessServer},
		"realm alone":      {"--realm", "acme"},
		"generation alone": {"--expect-generation", "g"},
		"both empty":       {"--server=", "--realm="},
		"an empty server":  {"--server=", "--realm", "acme"},
		"an empty CA":      {"--ca-cert-sha256="},
		"org and realm":    {"--server", cmdSessServer, "--realm", "acme", "--org", "other"},
		"yaml":             {"-o", "yaml"},
		"two gateways":     {"a", "b"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			out, _, code := runSession(t, nil, append([]string{"vpn", "connect"}, args...)...)
			if code == 0 || strings.Contains(out, connect.APIVersion) {
				t.Fatalf("exit %d, output %q", code, out)
			}
		})
	}
}

// Every failure after the command line is one JSON line for a program.
func TestVPNConnectFailureIsJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("KUBECONFIG", home+"/none")
	out, _, code := runSession(t, nil, "vpn", "connect", "-o", "json")
	var s connect.Status
	if err := json.Unmarshal([]byte(out), &s); err != nil || code != 1 || strings.Count(out, "\n") != 1 {
		t.Fatalf("exit %d, %v, output %q", code, err, out)
	}
	if s.State != connect.StateFailed || s.Kind != connect.Kind || s.Error == nil || s.Error.Code != connect.CodeSignIn {
		t.Fatalf("got %+v", s)
	}
}

// A program that keeps the pipe open and does not read it.
func TestPatientWriter(t *testing.T) {
	r, w := io.Pipe()
	p := newPatientWriter(w)
	for i := range 10 * patientLines {
		if _, err := fmt.Fprintf(p, "%d\n", i); err != nil {
			t.Fatal(err)
		}
	}
	began := time.Now()
	p.finish()
	if d := time.Since(began); d < patientEnd || d > 5*patientEnd {
		t.Fatalf("finished after %s", d)
	}
	// What it reads after all ends with the last line.
	last := make(chan string)
	go func() {
		var line string
		for in := bufio.NewScanner(r); in.Scan(); {
			line = in.Text()
		}
		last <- line
	}()
	<-p.done
	_ = w.Close()
	if got := <-last; got != fmt.Sprint(10*patientLines-1) {
		t.Fatalf("the last line is %q", got)
	}
}

// The current context's sign-in: an outage says nothing about it, and another
// login is not taken over.
func TestVPNConnectWithTheContext(t *testing.T) {
	s, mgr := newCmdSession(t, time.Hour)
	kubeconfig := `{"apiVersion":"v1","kind":"Config","current-context":"kube-dc/example.test/acme/dev",
"clusters":[{"name":"c","cluster":{"server":"` + cmdSessServer + `"}}],"users":[{"name":"u","user":{}}],
"contexts":[{"name":"kube-dc/example.test/acme/dev","context":{"cluster":"c","user":"u","namespace":"acme-dev"}}]}`
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(kubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	account, err := vpnContextAccount("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := account.client(t.Context()); err != nil {
		t.Fatal(err)
	}
	creds, err := mgr.LoadForRealm(cmdSessServer, "acme")
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }
	s.mu.Unlock()
	expired := *creds
	expired.AccessTokenExpiry = time.Now().Add(-time.Minute)
	if err := mgr.Save(&expired); err != nil {
		t.Fatal(err)
	}
	var final *connect.Error
	if _, err := account.client(t.Context()); err == nil || errors.As(err, &final) {
		t.Fatalf("an outage of the sign-in service: %v", err)
	}
	if meant, err := vpnContextAccount(""); err == nil || meant.server != cmdSessServer || meant.organization != "acme" {
		t.Fatalf("which cloud was meant is lost: %+v, %v", meant, err)
	}
	creds.Generation = config.NewGeneration()
	if err := mgr.Save(creds); err != nil {
		t.Fatal(err)
	}
	_, err = account.client(t.Context())
	wantSignIn(t, err)
}
