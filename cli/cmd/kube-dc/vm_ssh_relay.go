package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/gorilla/websocket"
	"github.com/shalb/kube-dc/cli/internal/backend"
)

const (
	vmSSHRelayWriteSize = 64 * 1024
	vmSSHRelayReadLimit = 1024 * 1024
	vmSSHRelayWriteTime = 15 * time.Second
)

func connectVMSSHRelay(
	ctx context.Context,
	issued *backend.VMSSHCertificate,
	open func(context.Context, string) (*websocket.Conn, error),
	connect func([]string) error,
) error {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return fmt.Errorf("listen for local SSH client: %w", err)
	}
	defer listener.Close()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	stopListening := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stopListening()

	streamDone := make(chan error, 1)
	go func() {
		streamDone <- serveVMSSHRelay(ctx, listener, issued.Relay, open)
	}()

	// The target and one-use ticket stay in the parent process. The SSH
	// executable connects to the loopback port and still checks the VM pin.
	target := *issued
	target.Host = "127.0.0.1"
	target.Port = listener.Addr().(*net.TCPAddr).Port
	args := append([]string{"-o", "ServerAliveInterval=30", "-o", "ServerAliveCountMax=3"}, vmSSHArguments(&target)...)
	sshErr := connect(args)
	stop()
	if relayErr := <-streamDone; relayErr != nil {
		var closed *websocket.CloseError
		if errors.As(relayErr, &closed) {
			// The server can close its relay as soon as the VM's SSH
			// channel ends. Keep an authenticated OpenSSH exit status.
			var sshExit *exitCodeError
			if sshErr == nil || errors.As(sshErr, &sshExit) && sshExit.code != 255 {
				return sshErr
			}
			return fmt.Errorf("the backend closed the SSH relay (WebSocket status %d)", closed.Code)
		}
		return fmt.Errorf("private VM SSH relay: %w", relayErr)
	}
	return sshErr
}

func serveVMSSHRelay(
	ctx context.Context,
	listener *net.TCPListener,
	ticket *backend.VMSSHRelayTicket,
	open func(context.Context, string) (*websocket.Conn, error),
) error {
	local, err := listener.AcceptTCP()
	_ = listener.Close()
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer local.Close()

	// Bound ticket redemption by its validity window. After a successful
	// upgrade the backend owns the lifetime of the authenticated session.
	upgradeCtx, cancel := context.WithDeadline(ctx, ticket.ExpiresAt)
	relay, err := open(upgradeCtx, ticket.Ticket)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer relay.Close()
	return bridgeVMSSHRelay(ctx, local, relay)
}

func bridgeVMSSHRelay(ctx context.Context, local net.Conn, relay *websocket.Conn) error {
	closeStream := func() {
		_ = relay.Close()
		_ = local.Close()
	}
	stop := context.AfterFunc(ctx, closeStream)
	defer stop()
	relay.SetReadLimit(vmSSHRelayReadLimit)
	done := make(chan error, 2)
	go func() { done <- readVMSSHRelay(relay, local) }()
	go func() { done <- writeVMSSHRelay(relay, local) }()
	err := <-done
	stopped := ctx.Err() != nil
	if !stopped && errors.Is(err, io.EOF) {
		_ = relay.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	}
	closeStream()
	<-done
	if stopped || errors.Is(err, io.EOF) || websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		return nil
	}
	return err
}

func readVMSSHRelay(relay *websocket.Conn, local net.Conn) error {
	for {
		kind, message, err := relay.NextReader()
		if err != nil {
			return err
		}
		if kind != websocket.BinaryMessage {
			return fmt.Errorf("expected binary SSH bytes from the relay")
		}
		if err := local.SetWriteDeadline(time.Now().Add(vmSSHRelayWriteTime)); err != nil {
			return err
		}
		if _, err := io.Copy(local, message); err != nil {
			return err
		}
	}
}

func writeVMSSHRelay(relay *websocket.Conn, local net.Conn) error {
	buf := make([]byte, vmSSHRelayWriteSize)
	for {
		n, readErr := local.Read(buf)
		if n > 0 {
			if err := relay.SetWriteDeadline(time.Now().Add(vmSSHRelayWriteTime)); err != nil {
				return err
			}
			if err := relay.WriteMessage(websocket.BinaryMessage, buf[:n]); err != nil {
				return err
			}
		}
		if readErr != nil {
			return readErr
		}
	}
}
