package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/pem"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/pkg/credential"
	"github.com/spf13/cobra"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	vmSSHHostKeyAlias  = "kube-dc-vm"
	vmSSHMaxCertAge    = 5 * time.Minute
	vmSSHClockSkew     = 5 * time.Second
	vmSSHIdentityFile  = "identity"
	vmSSHCertFile      = vmSSHIdentityFile + "-cert.pub"
	vmSSHKnownHostFile = "known_hosts"
)

var (
	vmSSHAccount   = regexp.MustCompile(`^kdc-vm-[0-9a-f]{1,24}$`)
	vmSSHPrincipal = regexp.MustCompile(`^kdc-vm-[0-9a-f]{64}$`)
)

func sshCmd() *cobra.Command {
	parent := &cobra.Command{Use: "ssh", Short: "Connect to a managed virtual machine"}
	parent.AddCommand(sshVMCmd())
	return parent
}

func sshVMCmd() *cobra.Command {
	var expectedUID, caPath string
	var relay bool
	cmd := &cobra.Command{
		Use:   "vm <project>/<vm>",
		Short: "Open a managed VM shell with a short-lived SSH certificate",
		Long:  "Open a shell using the tenant identity in the current kube-dc context. Use --relay when the VM is reachable only on its private network.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, vm, err := parseVMSSHTarget(args[0])
			if err != nil {
				return err
			}
			if expectedUID != "" && !validVMSSHUID(expectedUID) {
				return fmt.Errorf("invalid --vm-uid")
			}
			executable, err := exec.LookPath("ssh")
			if err != nil {
				return fmt.Errorf("OpenSSH client executable ssh is required: %w", err)
			}
			ctx, stop := vmSSHContext(cmd.Context())
			defer stop()
			scope, err := resolveScopeWithCredentialLoad("", func(provider *credential.Provider, server, realm string) (*config.Credentials, error) {
				if realm == "" || realm == "master" || realm == "sso" || len(validation.IsDNS1123Label(realm)) != 0 {
					return nil, fmt.Errorf("select a tenant Project context with kube-dc use")
				}
				return provider.LoadAndRefreshVerified(ctx, server, realm)
			})
			if ctx.Err() != nil {
				return &exitCodeError{code: 130, msg: "SSH connection stopped"}
			}
			if err != nil {
				return err
			}
			if len(validation.IsDNS1123Subdomain(scope.Domain)) != 0 {
				return fmt.Errorf("the active kube-dc context has an invalid backend domain")
			}
			ca := ""
			if caPath != "" {
				ca, err = readLoginCA(caPath)
				if err != nil {
					return fmt.Errorf("read backend CA: %w", err)
				}
			}
			client, err := backend.New(scope.Domain, scope.AccessToken, ca, false)
			if err != nil {
				return err
			}
			return openVMSSH(ctx, expectedUID, relay, func(ctx context.Context, key string) (*backend.VMSSHCertificate, error) {
				return client.IssueVMSSHCertificate(ctx, scope.Realm, project, vm, expectedUID, key, relay)
			}, func(dir string, issued *backend.VMSSHCertificate) error {
				connect := func(args []string) error { return runVMSSHClient(ctx, cmd, executable, dir, args) }
				if relay {
					return connectVMSSHRelay(ctx, issued, client.OpenVMSSHRelay, connect)
				}
				return connect(vmSSHArguments(issued))
			})
		},
	}
	cmd.Flags().StringVar(&expectedUID, "vm-uid", "", "Require the API to issue access for this exact VM UID")
	cmd.Flags().StringVar(&caPath, "backend-ca-cert", "", "PEM CA bundle for the backend HTTPS gateway")
	cmd.Flags().BoolVar(&relay, "relay", false, "Connect to the VM over the private SSH relay")
	return cmd
}

func runVMSSHClient(ctx context.Context, cmd *cobra.Command, executable, dir string, args []string) error {
	child := exec.CommandContext(ctx, executable, args...)
	child.Dir = dir
	child.Stdin, child.Stdout, child.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	child.Cancel = func() error {
		err := child.Process.Signal(os.Interrupt)
		if err != nil && !errors.Is(err, os.ErrProcessDone) {
			return child.Process.Kill()
		}
		return err
	}
	child.WaitDelay = 3 * time.Second
	err := child.Run()
	if ctx.Err() != nil {
		return &exitCodeError{code: 130, msg: "SSH connection stopped"}
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() > 0 {
		return &exitCodeError{code: exit.ExitCode(), msg: "OpenSSH: " + err.Error()}
	}
	if err != nil {
		return fmt.Errorf("OpenSSH: %w", err)
	}
	return nil
}

func vmSSHContext(ctx context.Context) (context.Context, context.CancelFunc) {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if runtime.GOOS != "windows" {
		signals = append(signals, syscall.SIGHUP)
	}
	return signal.NotifyContext(ctx, signals...)
}

func parseVMSSHTarget(value string) (string, string, error) {
	project, vm, valid := strings.Cut(value, "/")
	if !valid || len(validation.IsDNS1123Label(project)) != 0 || len(validation.IsDNS1123Subdomain(vm)) != 0 {
		return "", "", fmt.Errorf("specify the target as <project>/<vm> using Kubernetes names")
	}
	return project, vm, nil
}

func validVMSSHUID(uid string) bool {
	return len(validation.IsDNS1123Label(uid)) == 0
}

func openVMSSH(
	ctx context.Context,
	expectedUID string,
	relay bool,
	issue func(context.Context, string) (*backend.VMSSHCertificate, error),
	connect func(dir string, issued *backend.VMSSHCertificate) error,
) (runErr error) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return fmt.Errorf("generate VM SSH identity: %w", err)
	}
	defer clear(private)
	publicKey, err := ssh.NewPublicKey(public)
	if err != nil {
		return err
	}
	issueCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	issued, err := issue(issueCtx, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(publicKey))))
	cancel()
	if ctx.Err() != nil {
		return &exitCodeError{code: 130, msg: "SSH connection stopped"}
	}
	if err != nil {
		return fmt.Errorf("issue VM SSH certificate: %w", err)
	}
	hostKey, certificate, err := validateVMSSHCertificate(issued, expectedUID, publicKey, time.Now(), relay)
	if err != nil {
		return err
	}

	dir, err := newVMSSHCredentialDir()
	if err != nil {
		return fmt.Errorf("create private VM SSH credential directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("remove temporary VM SSH credentials: %w", err))
		}
	}()

	encoded, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		return fmt.Errorf("encode VM SSH identity: %w", err)
	}
	defer clear(encoded.Bytes)
	privatePEM := pem.EncodeToMemory(encoded)
	err = writeVMSSHFile(dir, vmSSHIdentityFile, privatePEM)
	clear(privatePEM)
	if err != nil {
		return fmt.Errorf("write VM SSH private key: %w", err)
	}
	if err := writeVMSSHFile(dir, vmSSHCertFile, ssh.MarshalAuthorizedKey(certificate)); err != nil {
		return fmt.Errorf("write VM SSH certificate: %w", err)
	}
	knownHost := knownhosts.Line([]string{vmSSHHostKeyAlias}, hostKey) + "\n"
	if err := writeVMSSHFile(dir, vmSSHKnownHostFile, []byte(knownHost)); err != nil {
		return fmt.Errorf("write VM SSH host pin: %w", err)
	}
	return connect(dir, issued)
}

func writeVMSSHFile(dir, name string, content []byte) error {
	file, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	return errors.Join(err, file.Close())
}

func validateVMSSHCertificate(issued *backend.VMSSHCertificate, expectedUID string, key ssh.PublicKey, now time.Time, relay bool) (ssh.PublicKey, *ssh.Certificate, error) {
	if issued == nil || !validVMSSHUID(issued.VMUID) || expectedUID != "" && expectedUID != issued.VMUID {
		return nil, nil, fmt.Errorf("the backend did not issue access for the expected VM")
	}
	if !vmSSHAccount.MatchString(issued.Username) {
		return nil, nil, fmt.Errorf("the backend did not provide a usable SSH login")
	}
	if relay {
		if issued.Transport != "relay" || !issued.Relay.Valid(now, issued.ExpiresAt) ||
			(issued.Host != "" && !validVMSSHHost(issued.Host)) || (issued.Port != 0 && issued.Port != 22) {
			return nil, nil, fmt.Errorf("the backend did not provide a usable private SSH relay")
		}
	} else if (issued.Transport != "" && issued.Transport != "direct") || issued.Relay != nil ||
		!validVMSSHHost(issued.Host) || issued.Port < 1 || issued.Port > 65535 {
		return nil, nil, fmt.Errorf("the backend did not provide a usable direct SSH endpoint")
	}
	hostKey, ok := parseSingleVMSSHPublicKey(issued.HostPublicKey)
	if !ok || hostKey.Type() != ssh.KeyAlgoED25519 || ssh.FingerprintSHA256(hostKey) != issued.HostKeyFingerprint {
		return nil, nil, fmt.Errorf("the backend did not provide a matching enrolled SSH host key")
	}
	certKey, ok := parseSingleVMSSHPublicKey(issued.Certificate)
	if !ok {
		return nil, nil, fmt.Errorf("the backend did not provide a valid SSH certificate")
	}
	cert, ok := certKey.(*ssh.Certificate)
	if !ok || cert.CertType != ssh.UserCert || cert.Key == nil || !bytes.Equal(cert.Key.Marshal(), key.Marshal()) ||
		len(cert.ValidPrincipals) != 1 || !vmSSHPrincipal.MatchString(cert.ValidPrincipals[0]) {
		return nil, nil, fmt.Errorf("the backend did not sign the requested SSH identity")
	}
	// The backend can end its authorization up to one second before the
	// certificate's whole-second expiry. The guest enforces both deadlines.
	expires := time.Unix(int64(cert.ValidBefore), 0)
	validAfter := time.Unix(int64(cert.ValidAfter), 0)
	if !issued.ExpiresAt.After(now) || expires.Before(issued.ExpiresAt) || expires.After(issued.ExpiresAt.Add(time.Second)) ||
		expires.After(now.Add(vmSSHMaxCertAge+vmSSHClockSkew)) || validAfter.After(now.Add(vmSSHClockSkew)) ||
		!validAfter.Before(expires) || expires.Sub(validAfter) > vmSSHMaxCertAge {
		return nil, nil, fmt.Errorf("the backend returned an expired or invalid SSH certificate lifetime")
	}
	checker := &ssh.CertChecker{Clock: func() time.Time {
		if validAfter.After(now) {
			return validAfter
		}
		return now
	}}
	if err := checker.CheckCert(cert.ValidPrincipals[0], cert); err != nil {
		return nil, nil, fmt.Errorf("the backend returned an invalid SSH certificate signature or options")
	}
	for extension := range cert.Extensions {
		if extension != "permit-pty" {
			return nil, nil, fmt.Errorf("the backend returned an unsupported SSH certificate extension")
		}
	}
	return hostKey, cert, nil
}

func parseSingleVMSSHPublicKey(value string) (ssh.PublicKey, bool) {
	if len(value) == 0 || len(value) > 8192 || strings.ContainsAny(strings.TrimSpace(value), "\r\n\x00") {
		return nil, false
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(value))
	return key, err == nil && len(options) == 0 && len(rest) == 0
}

func validVMSSHHost(value string) bool {
	if addr, err := netip.ParseAddr(value); err == nil {
		return addr.Zone() == "" && !addr.IsUnspecified() && !addr.IsMulticast()
	}
	return len(validation.IsDNS1123Subdomain(strings.TrimSuffix(strings.ToLower(value), "."))) == 0
}

func vmSSHArguments(issued *backend.VMSSHCertificate) []string {
	return []string{
		"-F", "none",
		"-o", "StrictHostKeyChecking=yes",
		"-o", "UserKnownHostsFile=" + vmSSHKnownHostFile,
		"-o", "GlobalKnownHostsFile=none",
		"-o", "HostKeyAlias=" + vmSSHHostKeyAlias,
		"-o", "HostKeyAlgorithms=" + ssh.KeyAlgoED25519,
		"-o", "UpdateHostKeys=no",
		"-o", "BatchMode=yes",
		"-o", "IdentitiesOnly=yes",
		"-o", "IdentityAgent=none",
		"-o", "PreferredAuthentications=publickey",
		// OpenSSH needs the Ed25519 private key to sign the certificate login.
		// The CLI generates one fresh, unregistered key per connection.
		"-o", "PubkeyAcceptedAlgorithms=" + ssh.CertAlgoED25519v01 + "," + ssh.KeyAlgoED25519,
		"-o", "CertificateFile=" + vmSSHCertFile,
		"-i", vmSSHIdentityFile,
		"-l", issued.Username,
		"-p", strconv.Itoa(issued.Port),
		"--", issued.Host,
	}
}
