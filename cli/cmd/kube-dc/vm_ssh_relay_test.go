package main

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/shalb/kube-dc/cli/internal/backend"
)

const testVMSSHRelayTicket = "v1.test-relay-ticket"

func TestVMSSHRelayRequiresMatchingPinAndTransport(t *testing.T) {
	t.Parallel()
	now := time.Now()
	key := testVMSSHKey(t).PublicKey()
	issued := testVMSSHCertificate(t, key, now, nil)
	issued.Host, issued.Port, issued.Transport = "", 0, "relay"
	issued.Relay = &backend.VMSSHRelayTicket{Ticket: testVMSSHRelayTicket, ExpiresAt: now.Add(20 * time.Second)}
	if _, _, err := validateVMSSHCertificate(&issued, testVMSSHUID, key, now, true); err != nil {
		t.Fatalf("rejected a relay certificate without a direct address: %v", err)
	}
	if _, _, err := validateVMSSHCertificate(&issued, testVMSSHUID, key, now, false); err == nil {
		t.Fatal("accepted relay when the user requested direct access")
	}
	for _, change := range []func(*backend.VMSSHCertificate){
		func(out *backend.VMSSHCertificate) { out.Transport = "direct" },
		func(out *backend.VMSSHCertificate) { out.Host = "-oProxyCommand=unexpected" },
		func(out *backend.VMSSHCertificate) { out.Port = 2222 },
		func(out *backend.VMSSHCertificate) { out.HostKeyFingerprint += "x" },
		func(out *backend.VMSSHCertificate) { out.Relay.Ticket = "v1.example \n" },
		func(out *backend.VMSSHCertificate) { out.Relay.ExpiresAt = now },
		func(out *backend.VMSSHCertificate) { out.Relay.ExpiresAt = now.Add(time.Minute) },
		func(out *backend.VMSSHCertificate) { out.Relay = nil },
	} {
		bad := issued
		ticket := *issued.Relay
		bad.Relay = &ticket
		change(&bad)
		if _, _, err := validateVMSSHCertificate(&bad, testVMSSHUID, key, now, true); err == nil {
			t.Fatal("accepted invalid relay issuance")
		}
	}
}

func testVMSSHRelaySocket(t *testing.T, ctx context.Context, args []string) net.Conn {
	t.Helper()
	portAt := slices.Index(args, "-p") + 1
	if portAt == 0 || portAt >= len(args) || args[len(args)-1] != "127.0.0.1" ||
		strings.Contains(strings.Join(args, " "), testVMSSHRelayTicket) {
		t.Fatalf("relay placed the ticket or wrong endpoint in OpenSSH arguments: %v", args)
	}
	socket, err := (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", args[portAt]))
	if err != nil {
		t.Fatal(err)
	}
	deadline, _ := ctx.Deadline()
	_ = socket.SetDeadline(deadline)
	return socket
}

func TestVMSSHPrivateRelayBinaryStream(t *testing.T) {
	for _, mode := range []string{"copy", "text", "oversized", "cancel", "early close", "late close"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			upgraded := make(chan struct{})
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RequestURI() != "/api/vm-ssh/relay" || r.Header.Get("Authorization") != "Bearer "+testVMSSHRelayTicket {
					t.Error("relay request did not use the token header on the fixed path")
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				upgrader := &websocket.Upgrader{}
				socket, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer socket.Close()
				close(upgraded)
				switch mode {
				case "text":
					_ = socket.WriteMessage(websocket.TextMessage, []byte("text rejected"))
				case "oversized":
					_ = socket.WriteMessage(websocket.BinaryMessage, make([]byte, vmSSHRelayReadLimit+1))
				case "early close", "late close":
					return
				default:
					socket.SetReadLimit(vmSSHRelayWriteSize)
					for {
						kind, bytes, err := socket.ReadMessage()
						if err != nil {
							return
						}
						if kind != websocket.BinaryMessage {
							t.Error("native relay wrote a nonbinary message")
							return
						}
						if err := socket.WriteMessage(websocket.BinaryMessage, bytes); err != nil {
							return
						}
					}
				}
			}))
			defer server.Close()
			ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
			client, err := backend.New("example.test", "tenant-token", string(ca), false)
			if err != nil {
				t.Fatal(err)
			}
			client.BaseURL = server.URL
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			issued := &backend.VMSSHCertificate{Relay: &backend.VMSSHRelayTicket{
				Ticket: testVMSSHRelayTicket, ExpiresAt: time.Now().Add(10 * time.Second),
			}}
			err = connectVMSSHRelay(ctx, issued, client.OpenVMSSHRelay, func(args []string) error {
				socket := testVMSSHRelaySocket(t, ctx, args)
				defer socket.Close()
				if mode == "copy" {
					payload := bytes.Repeat([]byte{0, 127, 255}, vmSSHRelayWriteSize)
					wrote := make(chan error, 1)
					go func() {
						_, err := socket.Write(payload)
						wrote <- err
					}()
					got := make([]byte, len(payload))
					if _, err := io.ReadFull(socket, got); err != nil {
						return err
					}
					if err := <-wrote; err != nil {
						return err
					}
					if !bytes.Equal(got, payload) {
						t.Error("relay corrupted a binary SSH stream")
					}
					if other, err := net.DialTimeout("tcp4", socket.RemoteAddr().String(), time.Second); err == nil {
						other.Close()
						t.Error("relay accepted a second local SSH connection")
					}
					return nil
				}
				if mode == "cancel" {
					select {
					case <-upgraded:
						cancel()
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				if n, err := socket.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
					t.Errorf("invalid stream was not closed without forwarding data: %d, %v", n, err)
				}
				if mode == "early close" {
					return &exitCodeError{code: 255, msg: "fixture SSH transport failed"}
				}
				return nil
			})
			switch mode {
			case "copy", "cancel", "late close":
				if err != nil {
					t.Fatalf("unexpected relay error: %v", err)
				}
			case "text":
				if err == nil || !strings.Contains(err.Error(), "expected binary SSH bytes") {
					t.Fatalf("expected a binary protocol error: %v", err)
				}
			case "oversized":
				if !errors.Is(err, websocket.ErrReadLimit) {
					t.Fatalf("expected a bounded frame error: %v", err)
				}
			case "early close":
				if err == nil || !strings.Contains(err.Error(), "WebSocket status 1006") {
					t.Fatalf("expected unexpected close to explain the native transport error: %v", err)
				}
			}
		})
	}
}

func testVMSSHRelayBackend(t *testing.T, guest string) *backend.Client {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/api/vm-ssh/relay" || r.Header.Get("Authorization") != "Bearer "+testVMSSHRelayTicket {
			t.Error("relay did not redeem the fixture ticket")
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		backendSocket, err := (&net.Dialer{}).DialContext(r.Context(), "tcp4", guest)
		if err != nil {
			t.Error(err)
			http.Error(w, "unavailable fixture", http.StatusBadGateway)
			return
		}
		defer backendSocket.Close()
		upgrader := &websocket.Upgrader{}
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer socket.Close()
		_ = bridgeVMSSHRelay(r.Context(), backendSocket, socket)
	}))
	t.Cleanup(server.Close)
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	client, err := backend.New("example.test", "tenant-token", string(ca), false)
	if err != nil {
		t.Fatal(err)
	}
	client.BaseURL = server.URL
	return client
}
