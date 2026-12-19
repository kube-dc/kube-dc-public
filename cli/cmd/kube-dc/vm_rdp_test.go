package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// The bridge carries binary frames both ways, drops the server's text frames
// (they are control messages, not RDP bytes) and sends a fresh token.
func TestBridgeRDPTunnelCarriesBytesAndRenews(t *testing.T) {
	renewed := make(chan string, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for {
			kind, data, err := ws.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.TextMessage {
				var message rdpRenew
				_ = json.Unmarshal(data, &message)
				renewed <- message.Token
				continue
			}
			_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"renewed"}`))
			_ = ws.WriteMessage(websocket.BinaryMessage, append([]byte("echo:"), data...))
		}
	}))
	defer server.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	client, local := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	previous := rdpRenewIntervalForTest(20 * time.Millisecond)
	defer rdpRenewIntervalForTest(previous)
	go func() {
		done <- bridgeRDPTunnel(ctx, local, ws, func(context.Context) (string, error) { return "fresh-token", nil })
	}()
	if _, err := client.Write([]byte{0x03, 0x00}); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 16)
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := client.Read(buffer)
	if err != nil || string(buffer[:n]) != "echo:\x03\x00" {
		t.Fatalf("read %q, %v", buffer[:n], err)
	}
	select {
	case token := <-renewed:
		if token != "fresh-token" {
			t.Fatalf("renewed with %q", token)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no renewal")
	}
	_ = client.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("bridge did not end with the client")
	}
}

func rdpRenewIntervalForTest(d time.Duration) time.Duration {
	previous := rdpRenewInterval
	rdpRenewInterval = d
	return previous
}
