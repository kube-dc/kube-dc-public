package credential

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestVMSSHRefreshRequiresVerifiedTLS(t *testing.T) {
	var requests atomic.Int32
	expiry := time.Now().Add(time.Hour)
	idp := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/auth/realms/"+testRealm+"/protocol/openid-connect/token" ||
			r.FormValue("refresh_token") != "refresh" {
			t.Errorf("unexpected refresh request: %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"access_token": testAccessToken(1, expiry), "refresh_token": "rotated",
		})
	}))
	defer idp.Close()
	_, manager := seedExpiredCredentials(t, idp.URL+"/auth", "refresh")
	cached, err := manager.LoadForRealm(testServer, testRealm)
	if err != nil {
		t.Fatal(err)
	}
	cached.Insecure = true
	if err := manager.Save(cached); err != nil {
		t.Fatal(err)
	}
	provider := &Provider{credMgr: manager}
	if _, err := provider.LoadAndRefreshVerified(context.Background(), testServer, testRealm); err == nil || requests.Load() != 0 {
		t.Fatal("verified refresh used the cached TLS bypass")
	}
	cached.CACert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: idp.Certificate().Raw}))
	if err := manager.Save(cached); err != nil {
		t.Fatal(err)
	}
	got, err := provider.LoadAndRefreshVerified(context.Background(), testServer, testRealm)
	if err != nil || !got.IsAccessTokenValid() || got.RefreshToken != "rotated" || !got.Insecure || requests.Load() != 1 {
		t.Fatalf("verified refresh with trusted CA did not succeed: %v", err)
	}
}

func TestVMSSHRefreshRejectsCleartextAndRedirect(t *testing.T) {
	for _, tls := range []bool{false, true} {
		name := "cleartext"
		if tls {
			name = "same origin redirect"
		}
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.URL.Path == "/capture" {
					t.Error("verified refresh followed a redirect")
					return
				}
				http.Redirect(w, r, "/capture", http.StatusTemporaryRedirect)
			})
			idp := httptest.NewUnstartedServer(handler)
			if tls {
				idp.StartTLS()
			} else {
				idp.Start()
			}
			defer idp.Close()
			_, manager := seedExpiredCredentials(t, idp.URL, "refresh")
			cached, err := manager.LoadForRealm(testServer, testRealm)
			if err != nil {
				t.Fatal(err)
			}
			cached.Insecure = true
			if tls {
				cached.CACert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: idp.Certificate().Raw}))
			}
			if err := manager.Save(cached); err != nil {
				t.Fatal(err)
			}
			provider := &Provider{credMgr: manager}
			if _, err := provider.LoadAndRefreshVerified(context.Background(), testServer, testRealm); err == nil {
				t.Fatal("accepted an unsafe identity provider response")
			}
			expectedRequests := int32(0)
			if tls {
				expectedRequests = 1
			}
			if requests.Load() != expectedRequests {
				t.Fatalf("received %d refresh requests, expected %d", requests.Load(), expectedRequests)
			}
		})
	}
}
