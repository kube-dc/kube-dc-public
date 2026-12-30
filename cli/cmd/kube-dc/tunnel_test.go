package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/forward"
	"github.com/shalb/kube-dc/cli/internal/k8sapi"
	"github.com/shalb/kube-dc/cli/internal/vpn/connect"
)

func TestTunnelArguments(t *testing.T) {
	got, err := parseForwards(strings.Fields("web/svc/pg-1 5432 15433:5433 web/vm/build.example 8080:80"))
	if err != nil {
		t.Fatal(err)
	}
	want := []forward.Forward{
		{Project: "web", Kind: "service", Name: "pg-1", Local: 5432, Port: 5432},
		{Project: "web", Kind: "service", Name: "pg-1", Local: 15433, Port: 5433},
		{Project: "web", Kind: "vm", Name: "build.example", Local: 8080, Port: 80},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %+v, want %+v", got[i], want[i])
		}
	}
	for args, says := range map[string]string{
		"5432 web/svc/pg-1":                  "name the target before its port",
		"web/svc/pg-1 web/vm/build 80":       "web/svc/pg-1 needs a port",
		"web/svc/pg-1 5432 web/vm/build":     "web/vm/build needs a port",
		"web/svc/pg-1 5432 web/vm/b 5432:22": "port 5432 of this computer is named twice",
		"web/pg-1 5432":                      "not a target",
		"web/pod/pg-1 5432":                  "not a target",
		"../svc/pg-1 5432":                   "not a target",
		"web/svc/.. 5432":                    "not a target",
		"web/svc/pg-1/x 5432":                "not a target",
		"web/svc/pg-1 0":                     "not a port",
		"web/svc/pg-1 65536":                 "not a port",
		"web/svc/pg-1 :80":                   "not a port",
		"web/svc/pg-1 80:":                   "not a port",
		"web/svc/pg-1 1:2:3":                 "not a port",
		"web/svc/pg-1 http":                  "not a port",
	} {
		if _, err := parseForwards(strings.Fields(args)); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: got %v, want %q", args, err, says)
		}
	}
}

func kubeAccount(t *testing.T, objects map[string]string) vpnAccount {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := objects[r.URL.Path]
		switch {
		case !ok && !strings.Contains(r.URL.Path, "/acme-web/"):
			w.WriteHeader(http.StatusForbidden)
			body = `{"message":"forbidden"}`
		case !ok:
			w.WriteHeader(http.StatusNotFound)
			body = `{"message":"not found"}`
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return vpnAccount{server: srv.URL, organization: "acme", kube: func(context.Context) (*k8sapi.Client, error) {
		return k8sapi.New(srv.URL, "token", "", false)
	}}
}

func TestTunnelTargets(t *testing.T) {
	account := kubeAccount(t, map[string]string{
		"/api/v1/namespaces/acme-web/services/pg-1":                      `{"metadata":{"uid":"u-1"},"spec":{"ports":[{"port":53,"protocol":"UDP"},{"port":5432,"protocol":"TCP"},{"port":9187}]}}`,
		"/api/v1/namespaces/acme-web/services/dns":                       `{"metadata":{"uid":"u-2"},"spec":{"ports":[{"port":53,"protocol":"UDP"}]}}`,
		"/api/v1/namespaces/acme-web/services/out":                       `{"metadata":{"uid":"u-3"},"spec":{"type":"ExternalName","externalName":"example.test","ports":[{"port":80}]}}`,
		"/apis/kubevirt.io/v1/namespaces/acme-web/virtualmachines/build": `{"metadata":{"uid":"u-4"},"spec":{}}`,
	})
	find := func(args string) ([]forward.Forward, error) {
		forwards, err := parseForwards(strings.Fields(args))
		if err != nil {
			t.Fatal(err)
		}
		return forwards, findTargets(t.Context(), account, forwards)
	}
	got, err := find("web/svc/pg-1 5432 1:9187 web/vm/build 8080:80")
	if err != nil {
		t.Fatal(err)
	}
	for i, uid := range []string{"u-1", "u-1", "u-4"} {
		if got[i].UID != uid || got[i].Namespace != "acme-web" {
			t.Errorf("got %+v", got[i])
		}
	}
	for args, want := range map[string][2]string{
		"web/svc/gone 80":   {"not-found", "web/svc/gone does not exist."},
		"other/svc/pg-1 80": {"forbidden", "You have no access to other/svc/pg-1, or there is no such Project."},
		"web/svc/pg-1 53":   {"no-port", "web/svc/pg-1 has no TCP port 53; it has 5432, 9187."},
		"web/svc/dns 53":    {"no-port", "web/svc/dns has no TCP port."},
		"web/svc/out 80":    {"external", "stands for a name outside"},
	} {
		_, err := find(args)
		var said *forward.Error
		if !errors.As(err, &said) || said.Code != want[0] || !strings.Contains(said.Message, want[1]) {
			t.Errorf("%s: got %v, want %v", args, err, want)
		}
	}
	account.kube = func(context.Context) (*k8sapi.Client, error) { return nil, signInNeeded(errors.New("expired")) }
	var said *forward.Error
	if _, err := find("web/svc/pg-1 5432"); !errors.As(err, &said) || said.Code != forward.CodeSignIn {
		t.Errorf("got %v", err)
	}
	account.kube = func(context.Context) (*k8sapi.Client, error) { return nil, errors.New("no route to host") }
	if _, err := find("web/svc/pg-1 5432"); !errors.As(err, &said) || said.Code != forward.CodeUnreachable {
		t.Errorf("got %v", err)
	}
}

func TestTunnelList(t *testing.T) {
	account := kubeAccount(t, map[string]string{
		"/api/v1/namespaces/acme-web/services": `{"items":[
			{"metadata":{"name":"pg-1"},"spec":{"ports":[{"port":5432,"name":"postgres"},{"port":53,"protocol":"UDP"}]}},
			{"metadata":{"name":"dns"},"spec":{"ports":[{"port":53,"protocol":"UDP"}]}},
			{"metadata":{"name":"slr-pg-1"},"spec":{"clusterIP":"None","ports":[{"port":5432}]}},
			{"metadata":{"name":"slr-mine"},"spec":{"clusterIP":"10.96.0.9","ports":[{"port":443}]}},
			{"metadata":{"name":"out"},"spec":{"type":"ExternalName","ports":[{"port":80}]}}]}`,
		"/apis/kubevirt.io/v1/namespaces/acme-web/virtualmachines": `{"items":[{"metadata":{"name":"build"},"spec":{}}]}`,
		"/api/v1/namespaces/acme-none/services":                    `{"items":[]}`,
		"/api/v1/namespaces/acme-dev/services":                     `{"items":[{"metadata":{"name":"api"},"spec":{"ports":[{"port":80}]}}]}`,
	})
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"a","namespaces":["acme-web","acme","acme-dev","other-x"]}`))
	kube := account.kube
	account.kube = func(ctx context.Context) (*k8sapi.Client, error) {
		c, err := kube(ctx)
		c.AccessToken = "e30." + claims + ".x"
		return c, err
	}
	var info atomic.Value
	info.Store(`{"accessTunnel":{"enabled":true}}`)
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/platform/info" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = w.Write([]byte(info.Load().(string)))
	}))
	t.Cleanup(platform.Close)
	account.client = func(context.Context) (*backend.Client, error) {
		c, err := backend.New("example.test", "token", "", false)
		c.BaseURL = platform.URL
		return c, err
	}
	list := func(project string) (string, string) {
		l := tunnelTargets{Project: project}
		if err := l.read(t.Context(), account); err != nil {
			t.Fatal(err)
		}
		var text bytes.Buffer
		l.print(&text)
		b, _ := json.Marshal(l)
		return string(b), text.String()
	}
	if got, text := list(""); !strings.Contains(got, `"available":true,"projects":["dev","web"]`) || text != "dev\nweb\n" {
		t.Errorf("got %s %q", got, text)
	}
	got, text := list("web")
	if !strings.Contains(got, `"project":"web","targets":[{"kind":"service","name":"pg-1","ports":[{"port":5432,"name":"postgres"}]},{"kind":"service","name":"slr-mine","ports":[{"port":443}]},{"kind":"vm","name":"build"}]`) {
		t.Errorf("got %s", got)
	}
	if want := "TARGET             PORTS\nweb/svc/pg-1       5432\nweb/svc/slr-mine   443\nweb/vm/build       any\n"; text != want {
		t.Errorf("got\n%s", text)
	}
	// Not allowed to read machines: the Services are still there.
	if got, _ := list("dev"); !strings.Contains(got, `"targets":[{"kind":"service","name":"api","ports":[{"port":80}]}]`) {
		t.Errorf("got %s", got)
	}
	// Nothing in it is an answer too.
	if got, _ := list("none"); !strings.Contains(got, `"targets":[]`) {
		t.Errorf("got %s", got)
	}
	info.Store(`{"version":"v1"}`)
	if got, _ := list(""); !strings.Contains(got, `"available":false`) {
		t.Errorf("an older cloud: got %s", got)
	}
	var said *forward.Error
	if err := (&tunnelTargets{Project: "secret"}).read(t.Context(), account); !errors.As(err, &said) || said.Code != "forbidden" {
		t.Errorf("got %v", err)
	}
}

func runTunnelCmd(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	// Standard input stays open.
	in, keep := io.Pipe()
	defer keep.Close()
	return runTunnelWith(t, in, args...)
}

func runTunnelWith(t *testing.T, in io.Reader, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := tunnelCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetIn(in)
	cmd.SetArgs(args)
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	err = cmd.ExecuteContext(t.Context())
	return out.String(), errOut.String(), err
}

// A program gets each failure as a line with a code.
func TestTunnelJSONFailure(t *testing.T) {
	newCmdSession(t, time.Hour)
	args := []string{"web/svc/pg-1", "5432", "--server", cmdSessServer, "--realm", "other"}
	out, _, err := runTunnelCmd(t, append(args, "-o", "json")...)
	var s forward.Status
	if json.Unmarshal([]byte(out), &s) != nil || err == nil {
		t.Fatalf("%s, %v", out, err)
	}
	if s.APIVersion != "tunnel.kube-dc.com/v1" || s.Kind != "Tunnel" || s.State != "failed" || s.Organization != "other" ||
		s.Error == nil || s.Error.Code != "SignInNeeded" || len(s.Forwards) != 1 || s.Forwards[0].Name != "pg-1" {
		t.Fatalf("got %s", out)
	}
	if out, _, err := runTunnelCmd(t, args...); err == nil || out != "" {
		t.Fatalf("%q, %v", out, err)
	}
}

// Closed at once, before the ports are open: the last line is there all the same.
func TestTunnelEndsWithStandardInput(t *testing.T) {
	newCmdSession(t, time.Hour)
	out, _, err := runTunnelWith(t, strings.NewReader(""), "web/svc/pg-1", "5432", "--server", cmdSessServer, "--realm", "other", "-o", "json")
	var s forward.Status
	if json.Unmarshal([]byte(out), &s) != nil || (s.State != "ended") != (err != nil) {
		t.Fatalf("%s, %v", out, err)
	}
}

func TestTunnelRefusesHalfASignIn(t *testing.T) {
	newCmdSession(t, time.Hour)
	for _, args := range []string{
		"web/svc/pg-1 5432 -o json --server " + cmdSessServer,
		"web/svc/pg-1 5432 -o json --realm= --server=",
		"stdio web/svc/pg-1 5432 --realm acme",
		"stdio web/svc/pg-1 5432 -o json",
		"web/svc/pg-1 5432 -o yaml",
	} {
		if out, _, err := runTunnelCmd(t, strings.Fields(args)...); err == nil || out != "" {
			t.Errorf("%s: %q, %v", args, out, err)
		}
	}
}

func TestTunnelForPeople(t *testing.T) {
	var b bytes.Buffer
	report := tunnelReporter(nil, &b, false)
	s := forward.Status{State: forward.StateListening, Forwards: []forward.Forward{
		{Project: "web", Kind: "service", Name: "pg-1", Port: 5432, Address: "127.0.0.1:5432"},
		{Project: "web", Kind: "vm", Name: "build", Port: 80, Address: "127.0.0.1:8080"},
	}}
	report(s)
	s.Forwards[1].Error = &forward.Error{Code: "not-running", Message: "This virtual machine is not running."}
	report(s)
	report(s)
	s.Forwards[1].Error = nil
	report(s)
	s.State = forward.StateEnded
	report(s)
	want := `127.0.0.1:5432 is port 5432 of web/svc/pg-1.
127.0.0.1:8080 is port 80 of web/vm/build.
Press Ctrl-C to end.
127.0.0.1:8080: This virtual machine is not running.
`
	if b.String() != want {
		t.Fatalf("got\n%s", &b)
	}
}

// The two clients of one account use the same sign-in, and neither moves to
// that of a later login.
func TestTunnelAccountKeepsItsSignIn(t *testing.T) {
	s, mgr := newCmdSession(t, time.Hour)
	account, err := sessionAccount(t, "--ca-cert-sha256", s.ca.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	kube, err := account.kube(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c, err := account.client(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if kube.APIServerURL != cmdSessServer || kube.AccessToken == "" || kube.AccessToken != c.AccessToken {
		t.Fatalf("%s", kube.APIServerURL)
	}
	creds, err := mgr.LoadForRealm(cmdSessServer, "acme")
	if err != nil {
		t.Fatal(err)
	}
	creds.Generation = config.NewGeneration()
	if err := mgr.Save(creds); err != nil {
		t.Fatal(err)
	}
	_, err = account.kube(t.Context())
	var said *connect.Error
	if !errors.As(err, &said) || said.Code != connect.CodeSignIn {
		t.Fatalf("got %v", err)
	}
}
