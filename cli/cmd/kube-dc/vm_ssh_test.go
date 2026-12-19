package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"golang.org/x/crypto/ssh"
)

const testVMSSHUID = "11111111-2222-3333-4444-555555555555"

func TestVMSSHCommand(t *testing.T) {
	root := newRootCmd()
	command, _, err := root.Find([]string{"ssh", "vm"})
	if err != nil || command == nil || command.Name() != "vm" {
		t.Fatalf("VM SSH command is missing: %v", err)
	}
	for _, target := range []string{"project", "project/", "project/../../vm", "-project/vm", "project/-vm", "project/host:22"} {
		if _, _, err := parseVMSSHTarget(target); err == nil {
			t.Errorf("accepted input %q", target)
		}
	}
	if project, vm, err := parseVMSSHTarget("my-project/vm.build-1"); err != nil || project != "my-project" || vm != "vm.build-1" {
		t.Fatalf("parsed %s/%s: %v", project, vm, err)
	}
}

func testVMSSHKey(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func testVMSSHCertificate(t *testing.T, key ssh.PublicKey, now time.Time, modify func(*ssh.Certificate)) backend.VMSSHCertificate {
	t.Helper()
	return testVMSSHIssued(t, key, testVMSSHKey(t).PublicKey(), testVMSSHKey(t), now, modify)
}

func testVMSSHIssued(t *testing.T, key, host ssh.PublicKey, ca ssh.Signer, now time.Time, modify func(*ssh.Certificate)) backend.VMSSHCertificate {
	t.Helper()
	cert := &ssh.Certificate{
		Key:             key,
		CertType:        ssh.UserCert,
		ValidPrincipals: []string{"kdc-vm-" + strings.Repeat("a", 64)},
		ValidAfter:      uint64(now.Unix()),
		ValidBefore:     uint64(now.Add(5 * time.Minute).Unix()),
		Permissions:     ssh.Permissions{Extensions: map[string]string{"permit-pty": ""}},
	}
	if modify != nil {
		modify(cert)
	}
	if err := cert.SignCert(rand.Reader, ca); err != nil {
		t.Fatal(err)
	}
	return backend.VMSSHCertificate{
		VMUID: testVMSSHUID, Username: "kdc-vm-abc123", Host: "2001:db8::42", Port: 2222,
		HostPublicKey: string(ssh.MarshalAuthorizedKey(host)), HostKeyFingerprint: ssh.FingerprintSHA256(host),
		Certificate: string(ssh.MarshalAuthorizedKey(cert)), ExpiresAt: time.Unix(int64(cert.ValidBefore), 0).UTC(),
	}
}

func TestVMSSHCredentialPinAndCleanup(t *testing.T) {
	t.Parallel()
	var tempDir string
	var issuedPublicKey ssh.PublicKey
	endSession := errors.New("session ended")
	ctx := context.Background()
	err := openVMSSH(ctx, testVMSSHUID, false, func(ctx context.Context, public string) (*backend.VMSSHCertificate, error) {
		if _, deadline := ctx.Deadline(); !deadline {
			t.Error("issuance uses an unbounded HTTP context")
		}
		var ok bool
		issuedPublicKey, ok = parseSingleVMSSHPublicKey(public)
		if !ok || issuedPublicKey.Type() != ssh.KeyAlgoED25519 {
			t.Fatal("the client did not send one fresh Ed25519 public key")
		}
		out := testVMSSHCertificate(t, issuedPublicKey, time.Now(), nil)
		return &out, nil
	}, func(dir string, issued *backend.VMSSHCertificate) error {
		args := vmSSHArguments(issued)
		tempDir = dir
		for _, expected := range []string{
			"StrictHostKeyChecking=yes", "UserKnownHostsFile=known_hosts", "GlobalKnownHostsFile=none", "IdentitiesOnly=yes",
			"IdentityAgent=none", "PreferredAuthentications=publickey", "2001:db8::42",
			"PubkeyAcceptedAlgorithms=ssh-ed25519-cert-v01@openssh.com,ssh-ed25519", "CertificateFile=identity-cert.pub",
		} {
			if !slices.Contains(args, expected) {
				t.Errorf("missing SSH argument %q", expected)
			}
		}
		if len(args) < 2 || args[0] != "-F" || args[1] != "none" {
			t.Fatal("SSH must ignore ambient configuration")
		}
		for _, file := range []string{vmSSHIdentityFile, vmSSHCertFile, vmSSHKnownHostFile} {
			fi, err := os.Stat(filepath.Join(dir, file))
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0 {
				t.Fatalf("%s permissions %v", file, fi.Mode())
			}
		}
		pem, err := os.ReadFile(filepath.Join(dir, vmSSHIdentityFile))
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.ParsePrivateKey(pem)
		if err != nil || !bytes.Equal(issuedPublicKey.Marshal(), signer.PublicKey().Marshal()) {
			t.Fatalf("ephemeral identity does not match the issuance request: %v", err)
		}
		if executable, err := exec.LookPath("ssh"); err == nil {
			child := exec.Command(executable, append([]string{"-G"}, args...)...)
			child.Dir = dir
			config, err := child.Output()
			if err != nil {
				t.Fatalf("OpenSSH rejected generated options: %v", err)
			}
			if !bytes.Contains(config, []byte("\nidentityfile identity\n")) ||
				!bytes.Contains(config, []byte("\ncertificatefile identity-cert.pub\n")) ||
				!bytes.Contains(config, []byte("\nuserknownhostsfile known_hosts\n")) ||
				!bytes.Contains(config, []byte("\nhostkeyalias kube-dc-vm\n")) {
				t.Fatal("OpenSSH did not select the isolated files and host alias")
			}
		}
		return endSession
	})
	if !errors.Is(err, endSession) || tempDir == "" {
		t.Fatalf("unexpected connection result: %v", err)
	}
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("private directory still exists after OpenSSH exited: %v", err)
	}
}

func TestVMSSHRejectsMissingPrincipalBeforeSignatureCheck(t *testing.T) {
	// x/crypto refuses to sign a certificate without principals. Alter a
	// signed fixture and require the specific identity check to reject it.
	now := time.Now()
	key := testVMSSHKey(t).PublicKey()
	issued := testVMSSHCertificate(t, key, now, nil)
	parsed, ok := parseSingleVMSSHPublicKey(issued.Certificate)
	if !ok {
		t.Fatal("bad certificate fixture")
	}
	cert := parsed.(*ssh.Certificate)
	cert.ValidPrincipals = nil
	issued.Certificate = string(ssh.MarshalAuthorizedKey(cert))
	_, _, err := validateVMSSHCertificate(&issued, testVMSSHUID, key, now, false)
	if err == nil || !strings.Contains(err.Error(), "did not sign the requested SSH identity") {
		t.Fatalf("want SSH identity rejection, got %v", err)
	}
}

func TestVMSSHRejectsUnusableIssuance(t *testing.T) {
	t.Parallel()
	now := time.Now()
	client := testVMSSHKey(t).PublicKey()
	for _, test := range []struct {
		name   string
		change func(*backend.VMSSHCertificate)
		cert   func(*ssh.Certificate)
	}{
		{name: "different VM", change: func(out *backend.VMSSHCertificate) { out.VMUID = "other-vm" }},
		{name: "invalid account", change: func(out *backend.VMSSHCertificate) { out.Username = "root" }},
		{name: "flag injection", change: func(out *backend.VMSSHCertificate) { out.Host = "-oProxyCommand=command" }},
		{name: "invalid port", change: func(out *backend.VMSSHCertificate) { out.Port = 65536 }},
		{name: "wrong fingerprint", change: func(out *backend.VMSSHCertificate) { out.HostKeyFingerprint += "x" }},
		{name: "multiple host keys", change: func(out *backend.VMSSHCertificate) { out.HostPublicKey += out.HostPublicKey }},
		{name: "other key signed", cert: func(cert *ssh.Certificate) { cert.Key = testVMSSHKey(t).PublicKey() }},
		{name: "host certificate", cert: func(cert *ssh.Certificate) { cert.CertType = ssh.HostCert }},
		{name: "multiple principals", cert: func(cert *ssh.Certificate) { cert.ValidPrincipals = append(cert.ValidPrincipals, "extra") }},
		{name: "expired", cert: func(cert *ssh.Certificate) { cert.ValidBefore = cert.ValidAfter - 1 }},
		{name: "too long", cert: func(cert *ssh.Certificate) { cert.ValidBefore += 6 }},
		{name: "future start", cert: func(cert *ssh.Certificate) { cert.ValidAfter += 10 }},
		{name: "forwards enabled", cert: func(cert *ssh.Certificate) { cert.Extensions["permit-agent-forwarding"] = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			issued := testVMSSHCertificate(t, client, now, test.cert)
			if test.change != nil {
				test.change(&issued)
			}
			if _, _, err := validateVMSSHCertificate(&issued, testVMSSHUID, client, now, false); err == nil {
				t.Fatal("accepted an unusable issuance response")
			}
		})
	}
}

func TestVMSSHOpenSSHHandshake(t *testing.T) {
	executable, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("OpenSSH client unavailable")
	}
	for _, test := range []struct {
		name               string
		relay              bool
		mismatch           bool
		withoutCertificate bool
	}{
		{name: "direct"},
		{name: "direct requires the issued certificate", withoutCertificate: true},
		{name: "direct rejects a different host", mismatch: true},
		{name: "relay", relay: true},
		{name: "relay rejects a different host", relay: true, mismatch: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			const prompt = "managed certificate accepted"
			host, ca := testVMSSHKey(t), testVMSSHKey(t)
			pinnedKey := host.PublicKey()
			if test.mismatch {
				pinnedKey = testVMSSHKey(t).PublicKey()
			}
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()

			var authCalls, rawOffers atomic.Int32
			checker := &ssh.CertChecker{IsUserAuthority: func(candidate ssh.PublicKey) bool {
				return bytes.Equal(candidate.Marshal(), ca.PublicKey().Marshal())
			}}
			config := &ssh.ServerConfig{PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
				authCalls.Add(1)
				if conn.User() != "kdc-vm-abc123" {
					return nil, fmt.Errorf("expected the managed login account")
				}
				userCert, ok := key.(*ssh.Certificate)
				if !ok {
					rawOffers.Add(1)
					return nil, fmt.Errorf("expected a user certificate")
				}
				principal := "kdc-vm-" + strings.Repeat("a", 64)
				if !checker.IsUserAuthority(userCert.SignatureKey) {
					return nil, fmt.Errorf("expected a user certificate from the fixture CA")
				}
				if err := checker.CheckCert(principal, userCert); err != nil {
					return nil, err
				}
				return &userCert.Permissions, nil
			}}
			config.AddHostKey(host)
			serverDone := make(chan error, 1)
			go func() {
				c, err := listener.Accept()
				if err != nil {
					serverDone <- err
					return
				}
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(6 * time.Second))
				serverDone <- serveVMSSHTestSession(c, config, prompt)
			}()

			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			var relayClient *backend.Client
			if test.relay {
				relayClient = testVMSSHRelayBackend(t, listener.Addr().String())
			}
			var output, stderr []byte
			err = openVMSSH(ctx, testVMSSHUID, test.relay, func(_ context.Context, public string) (*backend.VMSSHCertificate, error) {
				key, ok := parseSingleVMSSHPublicKey(public)
				if !ok {
					t.Fatal("invalid CLI public key")
				}
				issued := testVMSSHIssued(t, key, pinnedKey, ca, time.Now(), nil)
				if test.relay {
					issued.Host, issued.Port, issued.Transport = "", 0, "relay"
					issued.Relay = &backend.VMSSHRelayTicket{Ticket: testVMSSHRelayTicket, ExpiresAt: time.Now().Add(15 * time.Second)}
				} else {
					issued.Host, issued.Port = "127.0.0.1", listener.Addr().(*net.TCPAddr).Port
				}
				return &issued, nil
			}, func(dir string, issued *backend.VMSSHCertificate) error {
				if test.withoutCertificate {
					if err := os.Remove(filepath.Join(dir, vmSSHCertFile)); err != nil {
						return err
					}
				}
				connect := func(args []string) error {
					child := exec.CommandContext(ctx, executable, append([]string{"-v"}, args...)...)
					child.Dir = dir
					var errorOutput bytes.Buffer
					child.Stderr = &errorOutput
					var commandErr error
					output, commandErr = child.Output()
					stderr = errorOutput.Bytes()
					return commandErr
				}
				if test.relay {
					return connectVMSSHRelay(ctx, issued, relayClient.OpenVMSSHRelay, connect)
				}
				return connect(vmSSHArguments(issued))
			})
			switch {
			case test.mismatch:
				if err == nil || authCalls.Load() != 0 || !bytes.Contains(stderr, []byte("Host key verification failed")) {
					t.Fatalf("host mismatch reached public-key authentication: %v, %s", err, stderr)
				}
			case test.withoutCertificate:
				if err == nil || rawOffers.Load() == 0 || !bytes.Contains(stderr, []byte("Permission denied (publickey)")) {
					t.Fatalf("raw identity was not rejected: %v, %s", err, stderr)
				}
			default:
				if err != nil || !bytes.Contains(output, []byte(prompt)) || authCalls.Load() == 0 || rawOffers.Load() != 0 {
					t.Fatalf("OpenSSH did not authenticate only with the managed certificate: %v, stdout %q, stderr %q", err, output, stderr)
				}
			}
			select {
			case err := <-serverDone:
				if err != nil && !test.mismatch && !test.withoutCertificate {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("fixture SSH server did not finish")
			}
		})
	}
}

func serveVMSSHTestSession(conn net.Conn, config *ssh.ServerConfig, prompt string) error {
	server, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return err
	}
	defer server.Close()
	go ssh.DiscardRequests(requests)
	for channel := range channels {
		if channel.ChannelType() != "session" {
			_ = channel.Reject(ssh.UnknownChannelType, "expected a session")
			continue
		}
		session, reqs, err := channel.Accept()
		if err != nil {
			return err
		}
		for req := range reqs {
			accept := req.Type == "shell"
			_ = req.Reply(accept, nil)
			if accept {
				if _, err := fmt.Fprintln(session, prompt); err != nil {
					return err
				}
				if _, err := session.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0})); err != nil {
					return err
				}
				if err := session.Close(); err != nil {
					return err
				}
				// Let OpenSSH finish its disconnect before closing the TCP
				// socket. Otherwise the fixture can send a spurious reset.
				_ = server.Wait()
				return nil
			}
		}
	}
	return errors.New("SSH connection closed before a shell was opened")
}
