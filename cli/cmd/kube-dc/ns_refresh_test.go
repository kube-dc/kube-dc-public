package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/config"
)

func nsTestAccessToken(t *testing.T, expiry time.Time, namespaces ...string) string {
	t.Helper()
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return enc(map[string]any{"alg": "none"}) + "." +
		enc(map[string]any{"exp": expiry.Unix(), "namespaces": namespaces}) + ".unsigned"
}

// `kube-dc ns` holds credentials it read a moment ago. If another process (the
// kubectl exec plugin, a background refresher) has refreshed them since, the
// refresh token in hand may already be spent: an identity provider that rotates
// refresh tokens rejects it. The command must pick up the other process's
// result from disk instead of presenting the old token.
func TestNamespacesFromTokenUsesARefreshAnotherProcessAlreadyMade(t *testing.T) {
	var grants atomic.Int32
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		grants.Add(1)
		// The refresh token this process holds was rotated away.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}))
	defer idp.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		t.Fatal(err)
	}
	const server = "https://kube-api.example.test:6443"
	stale := config.Credentials{
		Server:            server,
		KeycloakURL:       idp.URL,
		Realm:             "acme",
		ClientID:          "kube-dc",
		AccessToken:       nsTestAccessToken(t, time.Now().Add(-time.Hour), "acme-dev"),
		RefreshToken:      "refresh-spent",
		AccessTokenExpiry: time.Now().Add(-time.Hour),
	}
	// What the other process wrote after this one loaded its copy.
	fresh := stale
	fresh.AccessToken = nsTestAccessToken(t, time.Now().Add(15*time.Minute), "acme-dev", "acme-prod")
	fresh.RefreshToken = "refresh-current"
	fresh.AccessTokenExpiry = time.Now().Add(15 * time.Minute)
	if err := credMgr.Save(&fresh); err != nil {
		t.Fatal(err)
	}

	got := namespacesFromToken(&stale, credMgr, server)
	if want := []string{"acme-dev", "acme-prod"}; !reflect.DeepEqual(got, want) {
		t.Errorf("namespaces = %v, want %v from the token already on disk", got, want)
	}
	if n := grants.Load(); n != 0 {
		t.Errorf("presented a spent refresh token %d time(s); want no token request", n)
	}
	onDisk, err := credMgr.LoadForRealm(server, "acme")
	if err != nil || onDisk.RefreshToken != "refresh-current" {
		t.Errorf("stored refresh token = %v, %v; the other process's refresh must be left intact", onDisk, err)
	}
}
