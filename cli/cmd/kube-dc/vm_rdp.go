package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/pkg/credential"
	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/util/validation"
)

// How often a tunnel sends a fresh token; a variable for tests.
var rdpRenewInterval = time.Minute

const (
	rdpFrameBytes     = 64 * 1024
	rdpReadLimit      = 1024 * 1024
	rdpWriteTimeout   = 15 * time.Second
	rdpIssueTimeout   = 30 * time.Second
	rdpMaxConnections = 8
)

func rdpCmd() *cobra.Command {
	parent := &cobra.Command{Use: "rdp", Short: "Remote desktop to a Windows virtual machine"}
	parent.AddCommand(rdpVMCmd())
	return parent
}

func rdpVMCmd() *cobra.Command {
	var expectedUID, caPath string
	var listenPort int
	var open, showPassword bool
	cmd := &cobra.Command{
		Use:   "vm <project>/<vm>",
		Short: "Open a private RDP tunnel to a Windows VM",
		Long: "Listen on a local port and carry each RDP connection over the platform's private relay to the VM's " +
			"port 3389. The VM needs no public address. You need permission to change the VM. " +
			"Connect any RDP client to the printed address, or pass --open to start the system client.",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			project, vm, err := parseVMSSHTarget(args[0])
			if err != nil {
				return err
			}
			if expectedUID != "" && !validVMSSHUID(expectedUID) {
				return fmt.Errorf("invalid --vm-uid")
			}
			if listenPort < 0 || listenPort > 65535 {
				return fmt.Errorf("invalid --port")
			}
			ctx, stop := vmSSHContext(cmd.Context())
			defer stop()
			var provider *credential.Provider
			var server, realm string
			scope, err := resolveScopeWithCredentialLoad("", func(p *credential.Provider, s, r string) (*config.Credentials, error) {
				if r == "" || r == "master" || r == "sso" || len(validation.IsDNS1123Label(r)) != 0 {
					return nil, fmt.Errorf("select a tenant Project context with kube-dc use")
				}
				provider, server, realm = p, s, r
				return p.LoadAndRefreshVerified(ctx, s, r)
			})
			if ctx.Err() != nil {
				return &exitCodeError{code: 130, msg: "RDP tunnel stopped"}
			}
			if err != nil {
				return err
			}
			if len(validation.IsDNS1123Subdomain(scope.Domain)) != 0 {
				return fmt.Errorf("the active kube-dc context has an invalid backend domain")
			}
			ca := ""
			if caPath != "" {
				if ca, err = readLoginCA(caPath); err != nil {
					return fmt.Errorf("read backend CA: %w", err)
				}
			}
			namespace := realm + "-" + project
			// A fresh token for each ticket and renewal: the tunnel can outlive one.
			tokens := func(ctx context.Context) (string, error) {
				creds, err := provider.LoadAndRefreshVerified(ctx, server, realm)
				if err != nil {
					return "", err
				}
				return creds.AccessToken, nil
			}
			issue := func(ctx context.Context, uid string) (*backend.VMTunnelTicket, *backend.Client, error) {
				token, err := tokens(ctx)
				if err != nil {
					return nil, nil, fmt.Errorf("refresh login: %w", err)
				}
				client, err := backend.New(scope.Domain, token, ca, false)
				if err != nil {
					return nil, nil, err
				}
				issueCtx, cancel := context.WithTimeout(ctx, rdpIssueTimeout)
				defer cancel()
				ticket, err := client.IssueVMTunnel(issueCtx, namespace, vm, uid)
				return ticket, client, err
			}

			// Check access before listening, and pin the VM for every later connection.
			first, client, err := issue(ctx, expectedUID)
			if err != nil {
				return err
			}
			listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: listenPort})
			if err != nil {
				return fmt.Errorf("listen for the RDP client: %w", err)
			}
			defer listener.Close()
			address := listener.Addr().String()
			out := cmd.OutOrStdout()
			user := ""
			credentials, credErr := client.VMGuestCredentials(ctx, namespace, vm)
			if credErr == nil {
				user = credentials.Username
			}
			fmt.Fprintf(out, "RDP tunnel to %s/%s on %s\n", project, vm, address)
			switch {
			case credErr != nil:
				fmt.Fprintln(out, "Login: reveal the guest credentials on the VM page in the console.")
			case showPassword:
				fmt.Fprintf(out, "Login: %s  Password: %s\n", credentials.Username, credentials.Password)
			default:
				fmt.Fprintf(out, "Login: %s (password: --show-password, or Reveal guest credentials in the console)\n", credentials.Username)
			}
			fmt.Fprintln(out, "Press Ctrl+C to close the tunnel.")

			tunnel := &rdpTunnel{
				first: first,
				issue: func(ctx context.Context) (*backend.VMTunnelTicket, *backend.Client, error) {
					return issue(ctx, first.VMUID)
				},
				client: client,
				tokens: tokens,
				errOut: cmd.ErrOrStderr(),
			}
			serveCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			if open {
				done, err := startRDPClient(serveCtx, address, user)
				if err != nil {
					return err
				}
				if done != nil {
					// The tunnel ends with a client that stays in the foreground.
					go func() { <-done; cancel() }()
				}
			}
			tunnel.serve(serveCtx, listener)
			return nil
		},
	}
	cmd.Flags().StringVar(&expectedUID, "vm-uid", "", "Require this exact VM UID")
	cmd.Flags().IntVar(&listenPort, "port", 0, "Local port to listen on (default: a free port)")
	cmd.Flags().BoolVar(&open, "open", false, "Start the system RDP client (mstsc, Windows App or xfreerdp)")
	cmd.Flags().BoolVar(&showPassword, "show-password", false, "Print the guest password")
	cmd.Flags().StringVar(&caPath, "backend-ca-cert", "", "PEM CA bundle for the backend HTTPS gateway")
	return cmd
}

type rdpTunnel struct {
	mu     sync.Mutex
	first  *backend.VMTunnelTicket
	client *backend.Client
	issue  func(context.Context) (*backend.VMTunnelTicket, *backend.Client, error)
	tokens func(context.Context) (string, error)
	errOut io.Writer
}

// ticket returns the preflight ticket while it is fresh, then new ones.
func (t *rdpTunnel) ticket(ctx context.Context) (*backend.VMTunnelTicket, *backend.Client, error) {
	t.mu.Lock()
	first, client := t.first, t.client
	t.first = nil
	t.mu.Unlock()
	if first.Valid(time.Now()) {
		return first, client, nil
	}
	return t.issue(ctx)
}

// serve accepts RDP connections until ctx ends. An RDP client opens more than
// one TCP connection, and each gets its own one-use ticket.
func (t *rdpTunnel) serve(ctx context.Context, listener *net.TCPListener) {
	stopListening := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stopListening()
	slots := make(chan struct{}, rdpMaxConnections)
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		local, err := listener.AcceptTCP()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			_ = local.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			defer local.Close()
			if err := t.connect(ctx, local); err != nil && ctx.Err() == nil {
				fmt.Fprintf(t.errOut, "RDP connection: %v\n", err)
			}
		}()
	}
}

func (t *rdpTunnel) connect(ctx context.Context, local *net.TCPConn) error {
	ticket, client, err := t.ticket(ctx)
	if err != nil {
		return err
	}
	ws, err := client.OpenVMTunnel(ctx, ticket.Ticket)
	if err != nil {
		return err
	}
	defer ws.Close()
	return bridgeRDPTunnel(ctx, local, ws, t.tokens)
}

type rdpRenew struct {
	Type  string `json:"type"`
	Token string `json:"token"`
}

// bridgeRDPTunnel copies bytes both ways and sends a fresh token every minute,
// so the tunnel outlives one access token.
func bridgeRDPTunnel(ctx context.Context, local net.Conn, ws *websocket.Conn, tokens func(context.Context) (string, error)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = local.Close(); _ = ws.Close() })
	defer stop()
	ws.SetReadLimit(rdpReadLimit)
	var writeMu sync.Mutex
	write := func(kind int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(rdpWriteTimeout))
		return ws.WriteMessage(kind, data)
	}
	errs := make(chan error, 3)
	go func() {
		buffer := make([]byte, rdpFrameBytes)
		for {
			n, err := local.Read(buffer)
			if n > 0 {
				if werr := write(websocket.BinaryMessage, buffer[:n]); werr != nil {
					errs <- werr
					return
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				errs <- err
				return
			}
		}
	}()
	go func() {
		for {
			kind, data, err := ws.ReadMessage()
			if err != nil {
				var closed *websocket.CloseError
				if errors.As(err, &closed) {
					err = nil
				}
				errs <- err
				return
			}
			if kind != websocket.BinaryMessage {
				continue // "renewed" / "renew-failed": the next renewal retries.
			}
			if _, err := local.Write(data); err != nil {
				errs <- err
				return
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(rdpRenewInterval)
		defer ticker.Stop()
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				token, err := tokens(ctx)
				if err != nil || token == "" || token == last {
					continue
				}
				message, _ := json.Marshal(rdpRenew{Type: "renew", Token: token})
				if err := write(websocket.TextMessage, message); err != nil {
					errs <- err
					return
				}
				last = token
			}
		}
	}()
	err := <-errs
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// startRDPClient starts the platform's RDP client against the tunnel. The
// returned channel closes when a foreground client exits; nil when the client
// detaches (macOS opens the .rdp file in Windows App and returns).
func startRDPClient(ctx context.Context, address, user string) (<-chan struct{}, error) {
	host, port, _ := net.SplitHostPort(address)
	var command *exec.Cmd
	var cleanup func()
	switch runtime.GOOS {
	case "windows", "darwin":
		dir, err := os.MkdirTemp("", "kube-dc-rdp-")
		if err != nil {
			return nil, err
		}
		cleanup = func() { _ = os.RemoveAll(dir) }
		file := filepath.Join(dir, "vm.rdp")
		content := "full address:s:" + host + ":" + port + "\r\nprompt for credentials:i:1\r\n"
		if user != "" {
			content += "username:s:" + user + "\r\n"
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			cleanup()
			return nil, err
		}
		if runtime.GOOS == "windows" {
			command = exec.CommandContext(ctx, "mstsc", file)
		} else {
			command = exec.Command("open", file)
		}
	default:
		client := ""
		for _, name := range []string{"xfreerdp3", "xfreerdp"} {
			if path, err := exec.LookPath(name); err == nil {
				client = path
				break
			}
		}
		if client == "" {
			return nil, fmt.Errorf("no RDP client found: install FreeRDP (xfreerdp3), or connect your client to %s", address)
		}
		args := []string{"/v:" + host + ":" + port, "/cert:tofu"}
		if user != "" {
			args = append(args, "/u:"+user)
		}
		command = exec.CommandContext(ctx, client, args...)
	}
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Start(); err != nil {
		if cleanup != nil {
			cleanup()
		}
		return nil, fmt.Errorf("start the RDP client: %w", err)
	}
	if runtime.GOOS == "darwin" {
		go func() {
			_ = command.Wait()
			// Windows App reads the file after open returns; keep it briefly.
			time.Sleep(30 * time.Second)
			cleanup()
		}()
		return nil, nil
	}
	done := make(chan struct{})
	go func() {
		_ = command.Wait()
		if cleanup != nil {
			cleanup()
		}
		close(done)
	}()
	return done, nil
}
