package backend

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestNormaliseDomain(t *testing.T) {
	cases := map[string]string{
		"kube-dc.cloud":            "kube-dc.cloud",
		"https://kube-dc.cloud":    "kube-dc.cloud",
		"http://kube-dc.cloud":     "kube-dc.cloud",
		"https://kube-dc.cloud/":   "kube-dc.cloud",
		"  kube-dc.cloud  ":        "kube-dc.cloud",
		"https://kube-dc.cloud///": "kube-dc.cloud",
		"":                         "",
		" ":                        "",
	}
	for in, want := range cases {
		if got := normaliseDomain(in); got != want {
			t.Errorf("normaliseDomain(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestNew_RejectsPathLikeInput(t *testing.T) {
	for _, bad := range []string{
		"kube-dc.cloud/foo",
		"https://kube-dc.cloud/api/secrets",
		"kube-dc.cloud?x=1",
		"kube-dc.cloud#frag",
	} {
		if _, err := New(bad, "", "", true); err == nil {
			t.Errorf("New(%q) should have returned an error for path-like input", bad)
		}
	}
}

func TestNew_BaseURLPrependsBackendSubdomain(t *testing.T) {
	c, err := New("kube-dc.cloud", "tok", "", true)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if c.BaseURL != "https://backend.kube-dc.cloud" {
		t.Errorf("BaseURL = %q; want https://backend.kube-dc.cloud", c.BaseURL)
	}
}

func TestNew_NormalisesScheme(t *testing.T) {
	c, err := New("https://kube-dc.cloud/", "tok", "", true)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if c.BaseURL != "https://backend.kube-dc.cloud" {
		t.Errorf("BaseURL = %q; want https://backend.kube-dc.cloud", c.BaseURL)
	}
}

// A redirect from https to http on the same host would carry the token.
func TestRefuseRedirects(t *testing.T) {
	var leaked atomic.Bool
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Store(true)
		_, _ = w.Write([]byte(`{"gateways":[]}`))
	}))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer secure.Close()
	c := &Client{BaseURL: secure.URL, AccessToken: "secret", http: secure.Client()}
	_, err := c.RefuseRedirects().VPNGateways(t.Context(), "acme")
	var refused *VPNError
	if !errors.As(err, &refused) || refused.Status != http.StatusTemporaryRedirect || leaked.Load() {
		t.Fatalf("got %v, followed: %v", err, leaked.Load())
	}
}
