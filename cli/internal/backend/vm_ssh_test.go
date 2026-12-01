package backend

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVMSSHCertificateUsesVerifiedBackend(t *testing.T) {
	t.Parallel()
	const vmUID = "00000000-0000-1111-2222-333333333333"
	const publicKey = "ssh-ed25519 example-public-key"
	expiresAt := time.Now().Add(time.Minute).UTC().Truncate(time.Second)
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.EscapedPath() != "/api/vm-ssh/orgs/acme/projects/build/vms/runner-01/certificates" ||
			r.Header.Get("Authorization") != "Bearer tenant-token" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.EscapedPath())
		}
		body := map[string]string{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 2 ||
			body["publicKey"] != publicKey || body["vmUID"] != vmUID {
			t.Errorf("unexpected public issuance payload: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(VMSSHCertificate{VMUID: vmUID, ExpiresAt: expiresAt}); err != nil {
			t.Error(err)
		}
	}))
	defer ts.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw})
	client, err := New("example.test", "tenant-token", string(cert), false)
	if err != nil {
		t.Fatal(err)
	}
	client.BaseURL = ts.URL

	got, err := client.IssueVMSSHCertificate(context.Background(), "acme", "build", "runner-01", vmUID, publicKey, false)
	if err != nil || got.VMUID != vmUID || !got.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("unexpected issuance result: %+v, %v", got, err)
	}
}

func TestVMSSHCertificateRefusesRedirectAndLargeResponse(t *testing.T) {
	t.Parallel()
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/capture":
			t.Error("the CLI followed the redirect")
		case strings.Contains(r.URL.Path, "/oversized/"):
			_, _ = w.Write([]byte(strings.Repeat("x", 34*1024)))
		default:
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || body["publicKey"] == "" {
				t.Error("the API request must omit an unspecified UID")
			}
			http.Redirect(w, r, "/capture", http.StatusTemporaryRedirect)
		}
	}))
	defer ts.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw})
	client, err := New("example.test", "tenant-token", string(cert), false)
	if err != nil {
		t.Fatal(err)
	}
	client.BaseURL = ts.URL
	if _, err := client.IssueVMSSHCertificate(context.Background(), "acme", "build", "redirect", "", "public", false); err == nil {
		t.Fatal("accepted a redirect response")
	}
	if _, err := client.IssueVMSSHCertificate(context.Background(), "acme", "build", "oversized", "", "public", false); err == nil ||
		!strings.Contains(err.Error(), "response exceeded") {
		t.Fatalf("expected bounded certificate response, got %v", err)
	}
}

func TestVMSSHRelayUsesOnlyTheBackendOrigin(t *testing.T) {
	t.Parallel()
	const ticket = "v1.one-use-relay-ticket"
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/vm-ssh/orgs/acme/projects/build/vms/runner/certificates":
			if r.Header.Get("Authorization") != "Bearer tenant-token" {
				t.Error("certificate issuance did not use the tenant credential")
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 2 ||
				body["publicKey"] == "" || body["transport"] != "relay" {
				t.Errorf("unexpected private SSH request: %v, %v", body, err)
			}
			_ = json.NewEncoder(w).Encode(VMSSHCertificate{
				Transport: "relay", Relay: &VMSSHRelayTicket{Ticket: ticket, ExpiresAt: time.Now().Add(15 * time.Second)},
			})
		case vmSSHRelayPath:
			if r.Method != http.MethodGet || r.RequestURI != vmSSHRelayPath ||
				r.Header.Get("Authorization") != "Bearer "+ticket || r.Header.Get("Origin") != "" ||
				r.Header.Get("Sec-WebSocket-Protocol") != "" {
				t.Error("relay request carried unexpected credentials or protocol fields")
			}
			http.Redirect(w, r, "/capture", http.StatusTemporaryRedirect)
		default:
			t.Error("relay followed a redirect")
		}
	}))
	defer backend.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: backend.Certificate().Raw})
	client, err := New("example.test", "tenant-token", string(cert), false)
	if err != nil {
		t.Fatal(err)
	}
	client.BaseURL = backend.URL
	ctx := context.Background()
	issued, err := client.IssueVMSSHCertificate(ctx, "acme", "build", "runner", "", "public", true)
	if err != nil || issued.Transport != "relay" || issued.Relay == nil || issued.Relay.Ticket != ticket {
		t.Fatalf("unexpected private certificate response: %v", err)
	}
	if _, err := client.OpenVMSSHRelay(ctx, issued.Relay.Ticket); err == nil || !strings.Contains(err.Error(), "HTTP 307") ||
		strings.Contains(err.Error(), ticket) {
		t.Fatalf("websocket redirect did not fail without exposing the ticket: %v", err)
	}
	if _, err := client.OpenVMSSHRelay(ctx, "v1.a\r\nX-Fake: untrusted"); err == nil {
		t.Fatal("relay accepted an invalid Authorization value")
	}
	client.BaseURL = "http://" + strings.TrimPrefix(backend.URL, "https://")
	if _, err := client.OpenVMSSHRelay(ctx, ticket); err == nil {
		t.Fatal("relay accepted a cleartext backend")
	}
	if _, err := client.IssueVMSSHCertificate(ctx, "acme", "build", "runner", "", "public", false); err == nil {
		t.Fatal("certificate issuance accepted a cleartext backend")
	}
	insecure, err := New("example.test", "tenant-token", "", true)
	if err != nil {
		t.Fatal(err)
	}
	insecure.BaseURL = backend.URL
	if _, err := insecure.IssueVMSSHCertificate(ctx, "acme", "build", "runner", "", "public", false); err == nil {
		t.Fatal("certificate issuance accepted a TLS bypass")
	}
	if _, err := insecure.OpenVMSSHRelay(ctx, ticket); err == nil {
		t.Fatal("relay accepted a TLS bypass")
	}
}

func TestVMSSHRelayCancelsUnfinishedUpgrade(t *testing.T) {
	t.Parallel()
	received := make(chan struct{})
	release := make(chan struct{})
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(received)
		<-release
	}))
	defer backend.Close()
	defer close(release)
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: backend.Certificate().Raw})
	client, err := New("example.test", "", string(cert), false)
	if err != nil {
		t.Fatal(err)
	}
	client.BaseURL = backend.URL
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := client.OpenVMSSHRelay(ctx, "v1.one-use-relay-ticket")
		result <- err
	}()
	select {
	case <-received:
	case <-time.After(5 * time.Second):
		t.Fatal("upgrade request did not reach the backend")
	}
	cancel()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("canceled upgrade returned a connection")
		}
	case <-time.After(time.Second):
		t.Fatal("canceled upgrade did not close its connection")
	}
}
