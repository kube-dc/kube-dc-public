package backend

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRegistryLogin(t *testing.T) {
	const host = "kdc-managed-reg-112233.acme-web.example.org"
	const fixture = "fixture.synthetic.example"
	good := fmt.Sprintf(`{"host":%q,"username":"kube-dc","token":%q,"expiresAt":%q,"command":"must never run this"}`, host, fixture, time.Now().UTC().Add(10*time.Minute).Format(time.RFC3339))
	for _, tc := range []struct {
		name, reply, pin string
		status           int
		ok               bool
	}{
		{"pinned", good, host, 200, true}, {"default", good, "", 200, true},
		{"wrong host", good, "other.example.org", 200, false},
		{"invalid authority", strings.Replace(good, host, "--help", 1), "", 200, false},
		{"wrong user", strings.Replace(good, "kube-dc", "other", 1), "", 200, false},
		{"expired", strings.Replace(good, time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339)[:4], "2001", 1), "", 200, false},
		{"line break", strings.Replace(good, fixture, fixture+`\n`, 1), "", 200, false},
		{"empty", strings.Replace(good, fixture, "", 1), "", 200, false},
		{"malformed", good + fixture, "", 200, false},
		{"oversize", good + strings.Repeat(" ", 1<<20), "", 200, false},
		{"not registry", fixture, "", 400, false}, {"denied", fixture, "", 403, false}, {"expired session", fixture, "", 401, false},
		{"redirect", fixture, "", 307, false}, {"not ready", fixture, "", 409, false}, {"not found", fixture, "", 404, false},
		{"throttled", fixture, "", 429, false}, {"failure", fixture, "", 503, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.RequestURI() != "/api/ui/v1/managed-services/acme-web/instances/images/registry-token" || r.Header.Get("Authorization") != "Bearer tenant-input" || r.ContentLength != 0 {
					t.Error("unexpected request")
					http.Error(w, "bad request", 400)
					return
				}
				if tc.status == 307 {
					w.Header().Set("Location", "/unexpected")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.reply)
			}))
			defer server.Close()
			c := &Client{BaseURL: server.URL, http: server.Client(), AccessToken: "tenant-input"}
			called := false
			err := c.RegistryLogin(t.Context(), "acme-web", "images", tc.pin, func(target string, r io.Reader) error {
				if called || target != host {
					t.Error("wrong target or duplicate login")
				}
				called = true
				raw, e := io.ReadAll(r)
				if e != nil || string(raw) != fixture+"\n" {
					t.Error("incorrect password stream")
				}
				return nil
			})
			if called != tc.ok || (err == nil) != tc.ok {
				t.Fatal("unexpected login outcome")
			}
			if tc.status == 400 && !strings.Contains(err.Error(), "managed container registry") {
				t.Fatal("missing registry selection guidance")
			}
			if tc.status == 503 && !strings.Contains(err.Error(), "Organization registry setup") {
				t.Fatal("missing setup guidance")
			}
			if err != nil && (strings.Contains(err.Error(), fixture) || strings.Contains(err.Error(), "tenant-input")) {
				t.Fatal("response data exposed")
			}
		})
	}
}

func TestRegistryHost(t *testing.T) {
	for _, h := range []string{"images.acme-web.example.org", "images.example.org:5443", "images-acme-web.example.org"} {
		if !RegistryHost(h) {
			t.Errorf("rejected %q", h)
		}
	}
	for _, h := range []string{"", "localhost", "127.0.0.1", "images.localhost", "--help", "-a.example", "images.example:0", "images.example:90000", "images.example:x", "images.example:", "images.example:443:5", "https://images.example", "images.example/x", "images.example#q", "a@images.example", "images.example\n", "images.example bad", "images.example;true"} {
		if RegistryHost(h) {
			t.Errorf("accepted %q", h)
		}
	}
}

func TestRegistryLoginRequiresTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected request to untrusted endpoint")
	}))
	defer server.Close()
	c := &Client{BaseURL: server.URL, http: &http.Client{Transport: &http.Transport{}}, AccessToken: "fixture"}
	reject := func(string, io.Reader) error { t.Fatal("login called"); return nil }
	if c.RegistryLogin(t.Context(), "acme-web", "images", "", reject) == nil {
		t.Fatal("untrusted CA accepted")
	}
	c.BaseURL = strings.Replace(server.URL, "https://", "http://", 1)
	if c.RegistryLogin(t.Context(), "acme-web", "images", "", reject) == nil {
		t.Fatal("HTTP accepted")
	}
}
