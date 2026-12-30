package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/shalb/kube-dc/cli/internal/alerts"
	alertstui "github.com/shalb/kube-dc/cli/internal/alerts/tui"
	"github.com/shalb/kube-dc/cli/internal/auth"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/tui/screens"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/tui/screens/installrun"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/tui/screens/setupcheck"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/forward"
	"github.com/shalb/kube-dc/cli/internal/jwt"
	"github.com/shalb/kube-dc/cli/internal/kubeconfig"
	"github.com/shalb/kube-dc/cli/internal/vpn/connect"
	"github.com/shalb/kube-dc/cli/internal/vpn/service"
	"github.com/shalb/kube-dc/cli/pkg/credential"
	"github.com/spf13/cobra"
)

var version = "dev"

// starterBundleVersion is the platform bundle qualified with this CLI release.
// Installer and platform releases have independent immutable version histories.
var starterBundleVersion = "v0.9.41-rc1"

// Set by the paired candidate build after registry pull-back verification.
var starterBundleDigest string

func main() {
	rootCmd := newRootCmd()

	// Cobra prints "Error: <err>" itself, and the handler below prints the same
	// error again — so every failure has always been emitted twice. It went
	// unnoticed while messages were one-liners; a multi-line explanation makes
	// it obvious. main() is the single place that knows about the doctor's exit
	// codes, so it stays the printer and cobra stays quiet.
	rootCmd.SilenceErrors = true

	// kube-dc session trusts the system and the CA its caller approved, never
	// roots named by the environment. Removed before anything, the automatic
	// update included, can open a connection and load the system's roots.
	if len(os.Args) > 1 && os.Args[1] == "session" {
		scrubTrustOverrides()
	}

	// A newer release installs itself in the background (internal/selfupdate);
	// finishUpdate reports it once the command is done.
	finishUpdate := startAutoUpdate(os.Args[1:])
	err := rootCmd.Execute()
	finishUpdate()
	if err != nil {
		code, msg := classifyExecuteErr(err)
		if msg != "" {
			fmt.Fprintln(os.Stderr, msg)
		}
		os.Exit(code)
	}
}

// newRootCmd assembles the whole command tree. Split out of main() so tests can
// walk it — in particular so the operator-facing quickstart can be checked to
// only reference commands and flags that actually exist.
func newRootCmd() *cobra.Command {
	rootCmd := &cobra.Command{
		Use:   "kube-dc",
		Short: "Authenticate to Organizations and select Project contexts",
		Long: `Kube-DC CLI provides browser-based Organization authentication and
Project-scoped kubeconfig contexts.

It follows the same patterns as AWS CLI, GCloud, and other cloud provider CLIs:
- Browser-based OAuth login
- Device code login for headless machines
- Automatic token refresh
- Project context selection with kube-dc use
- Seamless kubectl integration`,
	}

	rootCmd.AddCommand(loginCmd())
	rootCmd.AddCommand(logoutCmd())
	rootCmd.AddCommand(useCmd())
	rootCmd.AddCommand(nsCmd())
	rootCmd.AddCommand(configCmd())
	rootCmd.AddCommand(credentialCmd())
	rootCmd.AddCommand(sessionCmd())
	rootCmd.AddCommand(alertsCmd())
	rootCmd.AddCommand(bootstrapCmd())
	rootCmd.AddCommand(secretsCmd())
	rootCmd.AddCommand(sshCmd())
	rootCmd.AddCommand(registryCmd())
	rootCmd.AddCommand(rdpCmd())
	rootCmd.AddCommand(vpnCmd())
	rootCmd.AddCommand(tunnelCmd())
	rootCmd.AddCommand(certificatesCmd())
	rootCmd.AddCommand(kmsCmd())
	rootCmd.AddCommand(appCmd())
	rootCmd.AddCommand(gitOpsCmd())
	rootCmd.AddCommand(orgsCmd())
	rootCmd.AddCommand(machineIdentitiesCmd())
	rootCmd.AddCommand(auditCmd())
	rootCmd.AddCommand(engineCmd())
	rootCmd.AddCommand(versionCmd())
	rootCmd.AddCommand(updateCmd())
	return rootCmd
}

// classifyExecuteErr decides the process exit code and what (if anything)
// to print for an error returned by rootCmd.Execute().
//
// Split out of main() so the contract is testable: main() itself calls
// os.Exit and cannot be exercised by a unit test, which is how the bug
// below survived.
//
//   - *doctorExitCodeErr (incl. wrapped): the command has ALREADY rendered
//     its full report, so exit with its code and print nothing.
//   - everything else: print the error and exit 1.
//
// The match MUST be on the concrete *doctorExitCodeErr. It was previously
// `var de interface{ ExitCode() int }`, and *exec.ExitError satisfies that
// too — so every failing child process (sops, kubectl, bao, ssh) took the
// silent path and exited with the child's status while printing nothing.
// `openbao setup-controller-auth` surfaced as exit=100 with zero bytes on
// stdout and stderr, with no way to diagnose it.
func classifyExecuteErr(err error) (code int, msg string) {
	if err == nil {
		return 0, ""
	}
	if errors.Is(err, setupcheck.ErrCancelled) {
		return 130, "setup check stopped"
	}
	if errors.Is(err, screens.ErrDemoStopped) {
		return 130, "setup demo stopped"
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, installrun.ErrAborted) {
		return 130, "installation stopped; check completed and uncertain effects before continuing"
	}
	var de *doctorExitCodeErr
	if errors.As(err, &de) {
		return de.ExitCode(), ""
	}
	// Our OWN exit-code error type, matched by concrete type rather than by an
	// anonymous interface. That distinction is the whole point: *exec.ExitError
	// also has ExitCode(), so an interface match silently propagated every
	// failing child process's status with no output at all — see
	// TestClassifyExecuteErr, which pins that regression. Opting in by type
	// means only errors we author participate.
	//
	// Needed because commands like `bootstrap accept` distinguish "not usable
	// yet" (1) from "cannot even read the cluster" (2), which is the reason to
	// script against them; collapsing both to 1 erases it. Unlike the doctor,
	// these DO print their message.
	var ce *exitCodeError
	if errors.As(err, &ce) {
		return ce.ExitCode(), ce.Error()
	}
	var ae *clusterinit.ActionRequiredError
	if errors.As(err, &ae) {
		return ae.ExitCode(), ae.Error()
	}
	return 1, err.Error()
}

func loginCmd() *cobra.Command {
	var domain string
	var org string
	var admin bool
	var deviceCode bool
	var caCertFile string
	var insecure bool
	var execCommand string

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with a Kube-DC server",
		Long: `Authenticate with a Kube-DC server using browser-based OAuth.

Opens your default browser for authentication. After successful login,
your credentials are cached and kubectl is configured automatically.

Use --device-code on a headless machine or over SSH. The CLI displays a URL
and code to approve in a browser on another device.

The domain is used to derive the API and login URLs:
  - API Server: https://kube-api.{domain}:6443
  - Keycloak:   https://login.{domain}

Two identity modes:
  --org <name>   Organization login against the per-Organization realm. Writes
                 one context named kube-dc/<domain>/<org>/<project> for each
                 accessible Project. Each context selects that Project's
                 backing namespace and pins the Organization realm.

  --admin        Platform-admin login against the master realm and the
                 'kube-dc-admin' OIDC client. Writes a single context
                 named kube-dc/<domain>/admin with cluster-wide RBAC
                 (via the platform:admin group claim).

The contexts run "kube-dc credential" as kubectl's credential plugin, and name
it as "kube-dc", which kubectl finds through PATH. A program that keeps its own
copy of kube-dc off PATH passes --exec-command with that copy's absolute path,
which is then written instead. Kube-DC Desktop does this.

The sign-in and every context are stored together, each file replaced in one
step. A login stopped with Ctrl+C or SIGTERM before it stored anything exits
with code 130 and leaves the previous sign-in and kubeconfig as they were; once
it is storing, it finishes first, then exits 0 (1 if storing failed).`,
		Example: `  # Organization login
  kube-dc login --domain stage.kube-dc.com --org shalb

  # Platform-admin login
  kube-dc login --domain kube-dc.cloud --admin

  # Headless machine / SSH login
  kube-dc login --domain kube-dc.cloud --org myorg --device-code

  # With CA certificate (for self-hosted)
  kube-dc login --domain internal.example.com --org myorg --ca-cert /path/to/ca.crt`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if admin && org != "" {
				return fmt.Errorf("--admin and --org are mutually exclusive (admin always uses the master realm)")
			}
			execPath, err := resolveExecCommand(execCommand)
			if err != nil {
				return err
			}
			// Past flag validation everything that can fail is a RUNTIME problem
			// (unknown realm, unreachable Keycloak, browser flow timeout). Dumping
			// the usage block in front of those buries the actual explanation —
			// which is the whole point of the realm pre-flight below.
			cmd.SilenceUsage = true
			// From here a stop either ends the login with nothing stored, or
			// waits until the sign-in and every context are (login_save.go).
			guard := startLoginGuard()
			if admin {
				return runAdminLogin(cmd.Context(), guard, domain, caCertFile, insecure, deviceCode, execPath)
			}
			return runLogin(cmd.Context(), guard, domain, org, caCertFile, insecure, deviceCode, execPath)
		},
	}

	cmd.Flags().StringVar(&domain, "domain", "", "Kube-DC domain (e.g., stage.kube-dc.com)")
	cmd.Flags().StringVar(&org, "org", "", "Organization (Keycloak realm). Mutually exclusive with --admin.")
	cmd.Flags().BoolVar(&admin, "admin", false, "Login as a platform admin against the master realm (cluster-wide RBAC)")
	cmd.Flags().StringVar(&caCertFile, "ca-cert", "", "Path to CA certificate file")
	cmd.Flags().BoolVar(&insecure, "insecure", false, "Skip TLS verification (not recommended)")
	cmd.Flags().BoolVar(&deviceCode, "device-code", false, "Authenticate by approving a code in a browser on another device (headless / SSH)")
	cmd.Flags().StringVar(&execCommand, "exec-command", "", "Absolute path of the kube-dc binary kubectl runs as its credential plugin (default: kube-dc, found through PATH)")

	return cmd
}

// execCommand is "" (kubectl finds kube-dc through PATH) or an absolute path
// already checked by resolveExecCommand.
func runLogin(ctx context.Context, guard *loginGuard, domain, org, caCertFile string, insecure, deviceCode bool, execCommand string) error {
	reader := bufio.NewReader(os.Stdin)

	// Prompt for domain if not provided
	if domain == "" {
		fmt.Print("Enter Kube-DC domain (e.g., stage.kube-dc.com): ")
		input, _ := reader.ReadString('\n')
		domain = strings.TrimSpace(input)
	}
	if domain == "" {
		return fmt.Errorf("domain is required")
	}

	// Prompt for organization if not provided
	if org == "" {
		fmt.Print("Enter Organization name: ")
		input, _ := reader.ReadString('\n')
		org = strings.TrimSpace(input)
	}
	if org == "" {
		return fmt.Errorf("Organization is required")
	}

	// Derive URLs from domain
	server := fmt.Sprintf("https://kube-api.%s:6443", domain)
	keycloakURL := fmt.Sprintf("https://login.%s", domain)

	// Load CA certificate if provided
	var caCertPEM string
	if caCertFile != "" {
		certData, err := readLoginCA(caCertFile)
		if err != nil {
			return err
		}
		caCertPEM = certData
		fmt.Printf("Using CA certificate from %s\n", caCertFile)
	}

	fmt.Printf("\n🔐 Logging in to %s (Organization: %s)\n", domain, org)
	fmt.Printf("   API Server: %s\n", server)
	fmt.Printf("   Keycloak:   %s\n\n", keycloakURL)

	// Confirm the realm exists BEFORE opening a browser. Keycloak answers an
	// unknown realm with a bare 404 page, so without this the user gets a
	// browser window showing "404" and no indication of what went wrong or
	// which value was rejected.
	//
	// The mistake this catches is not a typo — it is a genuine ambiguity in our
	// own naming. `kube-dc login` asks for the ORGANIZATION, but the thing a
	// tenant works in day to day is a PROJECT, and project namespaces are
	// `<org>-<project>`. Someone in org `test2` working on project `test2-2`
	// naturally enters `test2-2` and lands on a realm that does not exist
	// (reported 2026-07-20).
	if err := verifyRealmExists(keycloakURL, org, caCertPEM); err != nil {
		return err
	}

	// API trust must be established before storing credentials or claiming the
	// kubeconfig is ready. The discovered CA is scoped to the API, not OAuth.
	apiCACert, err := resolveLoginAPICA(ctx, domain, fmt.Sprintf("kube-dc-%s-%s", domain, org), server, caCertPEM, insecure)
	if err != nil {
		return err
	}
	oauthConfig := &auth.OAuthConfig{
		KeycloakURL: keycloakURL,
		Realm:       org,
		ClientID:    "kube-dc",
		CACert:      caCertPEM,
		Insecure:    insecure,
	}

	// Run OAuth flow
	tokenResponse, err := loginOAuth(ctx, oauthConfig, deviceCode)
	if err != nil {
		return fmt.Errorf("login failed: %w", err)
	}

	fmt.Println("\n✓ Authentication successful!")

	// Parse the access token to get user info
	claims, err := jwt.ParseToken(tokenResponse.AccessToken)
	if err != nil {
		return fmt.Errorf("failed to parse token: %w", err)
	}

	fmt.Printf("  User: %s\n", claims.Email)
	fmt.Printf("  Organization: %s\n", claims.Org)
	if len(claims.Namespaces) > 0 {
		fmt.Printf("  Accessible Projects (backing namespaces): %s\n", strings.Join(claims.Namespaces, ", "))
	}

	// Save credentials
	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		return fmt.Errorf("failed to initialize credentials manager: %w", err)
	}

	creds := &config.Credentials{
		Server:      server,
		KeycloakURL: keycloakURL,
		Realm:       org,
		ClientID:    "kube-dc",
		CACert:      caCertPEM,
		Insecure:    insecure,
		// A new login generation for every login, also one that reuses the
		// provider session: what a session reader attached to the previous
		// login sees as replaced.
		Generation: config.NewGeneration(),
	}
	storeTokens(creds, tokenResponse, claims)

	// Footgun guard: if $KUBECONFIG points at a non-default file, the
	// new contexts land THERE — not in ~/.kube/config — and tools like
	// kubectx that read ~/.kube/config by default won't see them.
	// Surfacing the destination + asking for confirmation prevents the
	// "I logged in but kubectx shows nothing" trap. It is asked before
	// anything is stored, so a "no" or a Ctrl+C here leaves both files as
	// they were.
	if err := warnIfNonDefaultKubeconfig(); err != nil {
		return err
	}

	kubeMgr, err := kubeconfig.NewManager()
	if err != nil {
		return fmt.Errorf("failed to initialize kubeconfig manager: %w", err)
	}

	// One context for each accessible Project, written in one save with the
	// sign-in. Include domain in names to support multiple kube-dc
	// installations.
	contexts := make([]kubeconfig.AddContextParams, 0, len(claims.Namespaces))
	for i, ns := range claims.Namespaces {
		params := tenantContextParams(domain, org, server, ns, apiCACert.CACert, insecure, i == 0, execCommand)
		params.UseSystemCA = apiCACert.UseSystemCA
		contexts = append(contexts, params)
	}
	if err := storeLogin(guard, credMgr, creds, kubeMgr, contexts); err != nil {
		return err
	}
	fmt.Println("  Credentials cached to ~/.kube-dc/credentials/")

	// An Organization with NO Project yields a token with no namespaces claim.
	// The loop above then writes zero contexts while everything still reports
	// success — authentication really did work, the token is valid and cached —
	// so the operator is left with a working login and a kubectl that has
	// nothing to talk to, and no hint as to why. Say it plainly instead of
	// printing "Kubeconfig updated" over an empty change.
	if len(claims.Namespaces) == 0 {
		fmt.Println()
		fmt.Println("  Authenticated, but NO kubectl context was created.")
		fmt.Printf("  Your token carries no Projects for organization %q, and tenant\n", org)
		fmt.Println("  contexts are created per Project — one Kubernetes namespace each.")
		fmt.Println()
		fmt.Println("  Ask an administrator to create a Project in your organization, or if")
		fmt.Println("  you administer it yourself:")
		fmt.Printf("    kubectl apply -f - <<'EOF'\n")
		fmt.Printf("    apiVersion: kube-dc.com/v1\n")
		fmt.Printf("    kind: Project\n")
		fmt.Printf("    metadata:\n      name: web\n      namespace: %s\n", org)
		fmt.Printf("    spec:\n      egressNetworkType: cloud\n")
		fmt.Printf("    EOF\n")
		fmt.Println()
		fmt.Println("  Then run this login again to pick up the new context.")
		return nil
	}

	fmt.Println("  Kubeconfig updated in ~/.kube/config")

	// Show next steps
	if len(claims.Namespaces) > 0 {
		projectName := claims.Namespaces[0]
		if strings.HasPrefix(projectName, org+"-") {
			projectName = strings.TrimPrefix(projectName, org+"-")
		}
		fmt.Printf("\n🚀 Ready! Current context: kube-dc/%s/%s/%s\n", domain, org, projectName)
		fmt.Println("\nTry: kubectl get pods")
	}

	return nil
}

// storeTokens puts what a login got from the provider into creds.
func storeTokens(creds *config.Credentials, tokens *auth.TokenResponse, claims *jwt.Claims) {
	// For offline tokens, RefreshExpiresIn is 0 which means "never expires"
	// We set a reasonable default of 30 days (standard for CLI tools like gcloud)
	refreshLife := 30 * 24 * time.Hour
	if tokens.RefreshExpiresIn > 0 {
		refreshLife = time.Duration(tokens.RefreshExpiresIn) * time.Second
	}
	creds.AccessToken = tokens.AccessToken
	creds.RefreshToken = tokens.RefreshToken
	creds.IDToken = tokens.IDToken
	creds.AccessTokenExpiry = claims.ExpiryTime()
	creds.RefreshTokenExpiry = time.Now().Add(refreshLife)
	creds.User = config.UserInfo{
		Email:      claims.Email,
		Org:        claims.Org,
		Groups:     claims.Groups,
		Namespaces: claims.Namespaces,
	}
}

// tenantContextParams keeps the security-sensitive relationship between a
// Project context and its Organization realm in one testable place, with the
// credential plugin command (--exec-command, "" for kube-dc through PATH).
func tenantContextParams(domain, org, server, namespace, caCertPEM string, insecure, setCurrent bool, execCommand string) kubeconfig.AddContextParams {
	projectName := namespace
	if strings.HasPrefix(namespace, org+"-") {
		projectName = strings.TrimPrefix(namespace, org+"-")
	}

	return kubeconfig.AddContextParams{
		Server:      server,
		ClusterName: fmt.Sprintf("kube-dc-%s-%s", domain, org),
		UserName:    fmt.Sprintf("kube-dc@%s/%s", domain, org),
		ContextName: fmt.Sprintf("kube-dc/%s/%s/%s", domain, org, projectName),
		Namespace:   namespace,
		CACert:      caCertPEM,
		Insecure:    insecure,
		SetCurrent:  setCurrent,
		Realm:       org,
		ExecCommand: execCommand,
	}
}

func logoutCmd() *cobra.Command {
	var server, realm string
	var all bool
	var removeContexts bool

	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Remove cached credentials",
		Long: `Remove cached credentials and optionally remove kubeconfig entries.

Without --realm, every sign-in of the server is removed. With --realm, only
that Organization's sign-in on that server is removed (the realm of a platform
admin is "master"), and --remove-contexts removes only its contexts. Other
Organizations and servers stay signed in.

The sign-in is deleted from this computer. The sign-in service is not
contacted, so a token that was already handed out works until it expires.

Exit codes with --realm: 0 the sign-in is gone, or there was none; 1 other
failure; 5 try again (another kube-dc holds the sign-in, nothing was removed);
6 another login replaced the sign-in meanwhile, and that one was kept; 8 the
cleanup is incomplete, and standard error names what was left.`,
		Example: `  # Logout from current server
  kube-dc logout

  # Logout from specific server
  kube-dc logout --server https://api.kube-dc.cloud

  # Logout from one Organization, and remove its contexts
  kube-dc logout --server https://kube-api.kube-dc.cloud:6443 --realm acme --remove-contexts

  # Logout from all servers
  kube-dc logout --all`,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Changed, not realm != "": an empty value (an unset variable in
			// a script) must not sign out every Organization of the server.
			if cmd.Flags().Changed("realm") {
				if realm == "" {
					return fmt.Errorf("--realm needs an Organization name")
				}
				cmd.SilenceUsage = true
				return runRealmLogout(cmd.OutOrStdout(), server, realm, removeContexts)
			}
			return runLogout(server, all, removeContexts)
		},
	}

	cmd.Flags().StringVar(&server, "server", "", "Kube-DC API server URL")
	cmd.Flags().StringVar(&realm, "realm", "", "Logout only from this Organization (Keycloak realm) of the server")
	cmd.Flags().BoolVar(&all, "all", false, "Logout from all servers")
	cmd.Flags().BoolVar(&removeContexts, "remove-contexts", false, "Also remove kubeconfig contexts")
	cmd.MarkFlagsMutuallyExclusive("all", "realm")

	return cmd
}

func runLogout(server string, all, removeContexts bool) error {
	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		return fmt.Errorf("failed to initialize credentials manager: %w", err)
	}

	if all {
		// Remove all credentials
		creds, err := credMgr.List()
		if err != nil {
			return fmt.Errorf("failed to list credentials: %w", err)
		}

		// Temporary files of saves that never finished belong to no listed
		// credential, and hold tokens all the same.
		credMgr.PurgeTemps()

		if len(creds) == 0 {
			fmt.Println("No credentials to remove.")
			return nil
		}

		for _, c := range creds {
			if err := credMgr.Delete(c.Server); err != nil {
				fmt.Printf("Warning: failed to remove credentials for %s: %v\n", c.Server, err)
			} else {
				fmt.Printf("Removed credentials for %s\n", c.Server)
			}

			if removeContexts {
				kubeMgr, _ := kubeconfig.NewManager()
				if kubeMgr != nil {
					kubeMgr.RemoveKubeDCContexts(c.Server)
				}
			}
		}
		fmt.Println("Logged out from all servers.")
		return nil
	}

	server, err = logoutServer(server)
	if err != nil {
		return err
	}

	// Remove credentials for specific server
	if err := credMgr.Delete(server); err != nil {
		return fmt.Errorf("failed to remove credentials: %w", err)
	}

	fmt.Printf("Removed credentials for %s\n", server)

	if removeContexts {
		kubeMgr, err := kubeconfig.NewManager()
		if err == nil {
			if err := kubeMgr.RemoveKubeDCContexts(server); err != nil {
				fmt.Printf("Warning: failed to remove kubeconfig contexts: %v\n", err)
			} else {
				fmt.Println("Removed kubeconfig contexts.")
			}
		}
	}

	return nil
}

// logoutServer returns the server a logout is for: the one named by --server,
// or that of the current context.
func logoutServer(server string) (string, error) {
	if server == "" {
		kubeMgr, err := kubeconfig.NewManager()
		if err == nil {
			kubeConfig, err := kubeMgr.Load()
			if err == nil && strings.HasPrefix(kubeConfig.CurrentContext, "kube-dc/") {
				for _, ctx := range kubeConfig.Contexts {
					if ctx.Name == kubeConfig.CurrentContext {
						for _, cluster := range kubeConfig.Clusters {
							if cluster.Name == ctx.Context.Cluster {
								server = cluster.Cluster.Server
								break
							}
						}
						break
					}
				}
			}
		}
	}

	if server == "" {
		return "", fmt.Errorf("no server specified and no kube-dc context active. Use --server or --all")
	}
	return server, nil
}

func useCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "use [domain/org/project|context]",
		Short: "Switch to a different Organization or Project context",
		Long: `Switch to a different Kube-DC context.

Pass domain/org/project or a full kube-dc/<domain>/<org>/<project> context
name. If no argument is provided, available Kube-DC contexts are listed.`,
		Example: `  # Switch to specific project
  kube-dc use kube-dc.cloud/shalb/demo

  # List available contexts
  kube-dc use`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUse(args)
		},
	}

	return cmd
}

func runUse(args []string) error {
	kubeMgr, err := kubeconfig.NewManager()
	if err != nil {
		return fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	kubeConfig, err := kubeMgr.Load()
	if err != nil {
		return fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	// Get all kube-dc contexts
	var kubedcContexts []string
	for _, ctx := range kubeConfig.Contexts {
		if strings.HasPrefix(ctx.Name, "kube-dc/") {
			kubedcContexts = append(kubedcContexts, ctx.Name)
		}
	}

	if len(kubedcContexts) == 0 {
		return fmt.Errorf("no kube-dc contexts found. Run: kube-dc login")
	}

	// If no argument, list contexts
	if len(args) == 0 {
		fmt.Println("Available kube-dc contexts:")
		for _, ctx := range kubedcContexts {
			marker := "  "
			if ctx == kubeConfig.CurrentContext {
				marker = "* "
			}
			fmt.Printf("%s%s\n", marker, ctx)
		}
		return nil
	}

	// Switch to specified context
	target := args[0]

	// Allow domain/org/project or the full kube-dc/domain/org/project name.
	contextName := target
	if !strings.HasPrefix(target, "kube-dc/") {
		contextName = "kube-dc/" + target
	}

	// Verify context exists
	found := false
	for _, ctx := range kubedcContexts {
		if ctx == contextName {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("context '%s' not found. Available: %v", contextName, kubedcContexts)
	}

	if err := kubeMgr.SetCurrentContext(contextName); err != nil {
		return fmt.Errorf("failed to switch context: %w", err)
	}

	fmt.Printf("Switched to context: %s\n", contextName)
	return nil
}

func nsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ns [project-namespace]",
		Short: "Select or list legacy Project backing namespaces",
		Long: `Compatibility command for selecting a Project's backing namespace.

This rewrites the namespace field of the current context; it does not switch
the context name. Prefer "kube-dc use <domain>/<org>/<project>" so the context
name and selected Project stay aligned.

If no argument is provided, accessible Project backing namespaces from the
current Organization token are listed.`,
		Example: `  # List accessible Project backing namespaces
  kube-dc ns

  # Select a backing namespace (compatibility behavior)
  kube-dc ns shalb-dev`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNs(args)
		},
	}

	return cmd
}

// namespacesFromToken returns the Projects named by the access token, refreshing
// it first when it is absent or expired.
//
// Best-effort by design: every failure returns nil so the caller falls back to
// whatever was cached. A user who can no longer reach Keycloak should still be
// able to switch between the Projects they last knew about.
func namespacesFromToken(creds *config.Credentials, credMgr *config.CredentialsManager, server string) []string {
	if namespaces, ok := liveTokenNamespaces(creds); ok {
		return namespaces
	}
	// A desktop-shared sign-in is renewed only by the credential provider's
	// rules (config.CredentialsManager.Shared).
	if credMgr.Shared(creds) {
		provider, err := credential.NewProvider()
		if err != nil {
			return nil
		}
		renewed, err := provider.LoadAndRefresh(server, creds.Realm)
		if err != nil {
			return nil
		}
		return renewed.User.Namespaces
	}
	// Take turns with any other process refreshing this credential (kubectl's
	// exec plugin, a background refresher) and look again before spending the
	// refresh token: see credential.Provider. Unlocked only where the
	// filesystem cannot lock; when another process still holds the lock, use
	// what is stored and leave the refresh to it.
	release, lockErr := credMgr.Lock(creds)
	if lockErr == nil {
		defer release()
	}
	busy := errors.Is(lockErr, config.ErrLockBusy)
	if lockErr == nil || busy {
		latest, err := credMgr.LoadForRealm(server, creds.Realm)
		if err != nil {
			// Logged out while we waited; saving now would undo that.
			return nil
		}
		*creds = *latest
		if namespaces, ok := liveTokenNamespaces(creds); ok {
			return namespaces
		}
	}
	// Shared while this waited: the provider renews it next time.
	if busy || creds.RefreshToken == "" || credMgr.Shared(creds) {
		return nil
	}
	usedRefreshToken := creds.RefreshToken
	tok, err := auth.RefreshToken(creds.KeycloakURL, creds.Realm, creds.ClientID,
		creds.RefreshToken, creds.CACert, creds.Insecure)
	if err != nil {
		return nil
	}
	claims, err := jwt.ParseToken(tok.AccessToken)
	if err != nil || !strings.EqualFold(claims.Type, "Bearer") {
		return nil // not an access token: not stored, as in credential.Provider
	}
	// Persist so the next command does not pay for another round trip. A failure
	// to save is not worth failing the command over — the list is already in hand.
	creds.AccessToken = tok.AccessToken
	if tok.RefreshToken != "" { // a provider that keeps it omits it
		creds.RefreshToken = tok.RefreshToken
	}
	creds.AccessTokenExpiry = claims.ExpiryTime()
	creds.User.Namespaces = claims.Namespaces
	// Not written when a login or logout changed the store meanwhile.
	_, _, _ = credMgr.SaveRefreshed(creds, usedRefreshToken, nil)
	return claims.Namespaces
}

// liveTokenNamespaces returns the Projects named by the stored access token,
// and false when there is no token or it has expired.
func liveTokenNamespaces(creds *config.Credentials) ([]string, bool) {
	if creds.AccessToken == "" {
		return nil, false
	}
	claims, err := jwt.ParseToken(creds.AccessToken)
	if err != nil || claims.IsExpired() {
		return nil, false
	}
	return claims.Namespaces, true
}

func runNs(args []string) error {
	// Get current context from kubeconfig
	kubeMgr, err := kubeconfig.NewManager()
	if err != nil {
		return fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	kubeConfig, err := kubeMgr.Load()
	if err != nil {
		return fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	// Check if current context is a kube-dc context
	if !strings.HasPrefix(kubeConfig.CurrentContext, "kube-dc/") {
		return fmt.Errorf("current context '%s' is not a kube-dc context", kubeConfig.CurrentContext)
	}

	// Find the server URL from the current context
	var serverURL string
	var currentNamespace string
	for _, ctx := range kubeConfig.Contexts {
		if ctx.Name == kubeConfig.CurrentContext {
			currentNamespace = ctx.Context.Namespace
			for _, cluster := range kubeConfig.Clusters {
				if cluster.Name == ctx.Context.Cluster {
					serverURL = cluster.Cluster.Server
					break
				}
			}
			break
		}
	}

	if serverURL == "" {
		return fmt.Errorf("could not find server URL for current context")
	}

	// Load credentials for the realm encoded in the current context. A machine
	// can cache Organization and platform-admin identities for the same server;
	// an unqualified load could otherwise select the wrong token.
	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		return fmt.Errorf("failed to load credentials: %w", err)
	}

	realm := realmFromContext(kubeConfig.CurrentContext)
	creds, err := credMgr.LoadForRealm(serverURL, realm)
	if err != nil {
		loginMode := fmt.Sprintf("--org %s", realm)
		if realm == "master" {
			loginMode = "--admin"
		}
		return fmt.Errorf("not logged in. Run: kube-dc login --domain %s %s", domainFromAPI(serverURL), loginMode)
	}

	// The ACCESS TOKEN is authoritative for which Projects a user may reach; the
	// cached user.namespaces is only a copy written at login time. Prefer the
	// token whenever it yields more, and REFRESH it when it is missing or stale.
	//
	// This matters because the web console's cloud shell seeds a credential file
	// with an empty access_token — it is handed only a refresh token — and with a
	// cached list that is at best the one Project the session was opened on.
	// Reading the cache alone therefore either failed outright ("no accessible
	// Projects") or, worse, silently presented one Project as the user's complete
	// access and hid the rest.
	namespaces := creds.User.Namespaces
	if fresh := namespacesFromToken(creds, credMgr, serverURL); len(fresh) > len(namespaces) {
		namespaces = fresh
	}

	if len(namespaces) == 0 {
		return fmt.Errorf("no accessible Projects found. Run: kube-dc login --domain %s --org %s",
			domainFromAPI(serverURL), realm)
	}

	// If no argument, list Project backing namespaces.
	if len(args) == 0 {
		fmt.Println("Accessible Project backing namespaces:")
		for _, ns := range namespaces {
			marker := "  "
			if ns == currentNamespace {
				marker = "* "
			}
			fmt.Printf("%s%s\n", marker, ns)
		}
		return nil
	}

	// Select a Project backing namespace on the current context.
	targetNs := args[0]

	// Validate namespace is in allowed list
	found := false
	for _, ns := range namespaces {
		if ns == targetNs {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("Project backing namespace '%s' is not in your accessible Projects: %v", targetNs, namespaces)
	}

	// Update kubeconfig
	if err := kubeMgr.SetNamespace(targetNs); err != nil {
		return fmt.Errorf("failed to set namespace: %w", err)
	}

	fmt.Printf("Selected Project backing namespace: %s\n", targetNs)
	return nil
}

func configCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage CLI configuration",
		Long:  `Manage CLI configuration including servers and preferences.`,
	}

	showCmd := &cobra.Command{
		Use:   "show",
		Short: "Show current configuration and credentials",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConfigShow()
		},
	}

	getContextsCmd := &cobra.Command{
		Use:   "get-contexts",
		Short: "List all kube-dc contexts",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUse(nil) // Reuse the use command's list functionality
		},
	}

	cmd.AddCommand(showCmd)
	cmd.AddCommand(getContextsCmd)

	return cmd
}

func runConfigShow() error {
	// Show current kubeconfig context
	kubeMgr, err := kubeconfig.NewManager()
	if err != nil {
		return fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	kubeConfig, err := kubeMgr.Load()
	if err != nil {
		return fmt.Errorf("failed to load kubeconfig: %w", err)
	}

	fmt.Println("=== Current Context ===")
	fmt.Printf("Context: %s\n", kubeConfig.CurrentContext)

	// Find the current Project's backing namespace.
	for _, ctx := range kubeConfig.Contexts {
		if ctx.Name == kubeConfig.CurrentContext {
			fmt.Printf("Backing namespace: %s\n", ctx.Context.Namespace)
			for _, cluster := range kubeConfig.Clusters {
				if cluster.Name == ctx.Context.Cluster {
					fmt.Printf("Server: %s\n", cluster.Cluster.Server)
					break
				}
			}
			break
		}
	}

	// Show cached credentials
	fmt.Println("\n=== Cached Credentials ===")
	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		fmt.Printf("Error loading credentials: %v\n", err)
		return nil
	}

	creds, err := credMgr.List()
	if err != nil {
		fmt.Printf("Error listing credentials: %v\n", err)
		return nil
	}

	if len(creds) == 0 {
		fmt.Println("No cached credentials.")
		return nil
	}

	for _, c := range creds {
		fmt.Printf("\nServer: %s\n", c.Server)
		fmt.Printf("  User: %s\n", c.User.Email)
		fmt.Printf("  Organization: %s\n", c.User.Org)
		fmt.Printf("  Groups: %v\n", c.User.Groups)
		fmt.Printf("  Accessible Project backing namespaces: %v\n", c.User.Namespaces)

		// Token status
		if c.IsAccessTokenValid() {
			fmt.Printf("  Access Token: valid (expires in %s)\n", time.Until(c.AccessTokenExpiry).Round(time.Second))
		} else {
			fmt.Printf("  Access Token: expired\n")
		}

		if c.IsRefreshTokenValid() {
			fmt.Printf("  Refresh Token: valid (expires in %s)\n", time.Until(c.RefreshTokenExpiry).Round(time.Second))
		} else {
			fmt.Printf("  Refresh Token: expired (re-login required)\n")
		}
	}

	return nil
}

func credentialCmd() *cobra.Command {
	var server string
	var realm string

	cmd := &cobra.Command{
		Use:    "credential",
		Short:  "Get credentials for kubectl (exec plugin)",
		Long:   `Returns an ExecCredential for kubectl. This command is typically called by kubectl, not directly by users.`,
		Hidden: false, // Make visible for debugging
		RunE: func(cmd *cobra.Command, args []string) error {
			if server == "" {
				return fmt.Errorf("--server flag is required")
			}
			// kubectl invokes this as an exec plugin, so its stderr is what the
			// user actually sees when a session expires. Printing the flag usage
			// block in front of "session expired" buries the one line that tells
			// them what to do — and they never typed the command anyway.
			cmd.SilenceUsage = true

			provider, err := credential.NewProvider()
			if err != nil {
				return err
			}

			// Realm-aware lookup when the kubeconfig context provides it (all
			// newly generated contexts do). Older tenant kubeconfigs call
			// without --realm and use the fail-closed legacy lookup in
			// credentials.Manager.
			cred, err := provider.GetCredentialForRealm(server, realm)
			if err != nil {
				return err
			}

			return cred.Output()
		},
	}

	cmd.Flags().StringVar(&server, "server", "", "Kube-DC API server URL")
	cmd.Flags().StringVar(&realm, "realm", "", "Keycloak realm (admin: master; Organization identity: Organization name). Optional; legacy kubeconfigs omit this.")
	cmd.MarkFlagRequired("server")

	return cmd
}

func versionCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Show version information",
		RunE: func(cmd *cobra.Command, args []string) error {
			switch output {
			case "":
				fmt.Fprintf(cmd.OutOrStdout(), "kube-dc CLI %s\n", version)
				return nil
			case "json":
				return json.NewEncoder(cmd.OutOrStdout()).Encode(versionInfo{
					Version:            version,
					SessionAPIVersions: []string{credential.SessionAPIVersion},
					SessionLogin:       true,
					VPNAPIVersions:     []string{connect.APIVersion},
					VPNConnect:         service.Supported,
					TunnelAPIVersions:  []string{forward.APIVersion},
				})
			}
			return fmt.Errorf("unknown output format %q; only json", output)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "Output format: json, or empty for text")
	return cmd
}

// versionInfo is what "kube-dc version -o json" prints. Programs such as
// Kube-DC Desktop decide by it whether they can use this kube-dc, so its
// fields are only ever added to. A kube-dc that does not know "-o json" is too
// old for kube-dc session.
type versionInfo struct {
	Version string `json:"version"`
	// SessionAPIVersions lists the kube-dc session contracts this kube-dc
	// speaks (apiVersion of the objects it prints).
	SessionAPIVersions []string `json:"sessionApiVersions"`
	// SessionLogin says that kube-dc session login and recover exist and run on
	// this system.
	SessionLogin bool `json:"sessionLogin"`
	// VPNAPIVersions lists the kube-dc vpn contracts this kube-dc speaks.
	VPNAPIVersions []string `json:"vpnApiVersions"`
	// VPNConnect says that kube-dc vpn connect runs on this system.
	VPNConnect bool `json:"vpnConnect"`
	// TunnelAPIVersions lists the kube-dc tunnel contracts this kube-dc
	// speaks.
	TunnelAPIVersions []string `json:"tunnelApiVersions"`
}

func alertsCmd() *cobra.Command {
	var severity string
	var source string
	var namespace string
	var output string
	var refresh int
	var alertmanagerURL string
	var portForward bool
	var cluster string

	cmd := &cobra.Command{
		Use:   "alerts",
		Short: "View and manage Alertmanager alerts",
		Long: `View and manage Alertmanager alerts in Kube-DC clusters.

Provides a terminal-based interface to browse, filter, and sort alerts
from Alertmanager. Uses an admin kubeconfig to reach Alertmanager via
kubectl port-forward by default. Mimir tenant auth will be added later.`,
		Example: `  # View alerts in TUI mode (auto port-forward)
  kube-dc alerts

  # Filter by severity
  kube-dc alerts --severity critical

  # Use an existing Alertmanager URL
  kube-dc alerts --alertmanager-url http://localhost:9093

  # Output as JSON
  kube-dc alerts --output json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAlerts(runAlertsOpts{
				Severity:        severity,
				Source:          source,
				Namespace:       namespace,
				Output:          output,
				Refresh:         refresh,
				AlertmanagerURL: alertmanagerURL,
				PortForward:     portForward,
				Cluster:         cluster,
			})
		},
	}

	cmd.Flags().StringVar(&severity, "severity", "", "Filter by severity (critical, warning, info, none)")
	cmd.Flags().StringVar(&source, "source", "", "Filter by source/component")
	cmd.Flags().StringVar(&namespace, "namespace", "", "Filter by namespace")
	cmd.Flags().StringVar(&output, "output", "tui", "Output format: tui (default), json, table")
	cmd.Flags().IntVar(&refresh, "refresh", 30, "Refresh interval in seconds")
	cmd.Flags().StringVar(&alertmanagerURL, "alertmanager-url", "", "Alertmanager URL (overrides ALERTMANAGER_URL env; disables port-forward)")
	cmd.Flags().BoolVar(&portForward, "port-forward", true, "Auto-start kubectl port-forward to Alertmanager when no URL is provided")
	cmd.Flags().StringVar(&cluster, "cluster", "", "Cluster name (shown in the TUI header)")

	// Suppression subcommands: silence / ack / silences / unsilence.
	addAlertSuppressionCommands(cmd)

	return cmd
}

type runAlertsOpts struct {
	Severity        string
	Source          string
	Namespace       string
	Output          string
	Refresh         int
	AlertmanagerURL string
	PortForward     bool
	Cluster         string
}

func runAlerts(opts runAlertsOpts) error {
	// Resolve Alertmanager endpoint.
	url := opts.AlertmanagerURL
	if url == "" {
		url = os.Getenv("ALERTMANAGER_URL")
	}

	var pf *alerts.PortForward
	if url == "" && opts.PortForward {
		pf = alerts.NewAlertmanagerPortForward()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := pf.Start(ctx); err != nil {
			return fmt.Errorf("port-forward to alertmanager failed: %w\n\nHint: set --alertmanager-url or pre-run\n  kubectl port-forward -n monitoring svc/prom-operator-alertmanager 9093:9093", err)
		}
		defer pf.Stop()
		url = pf.URL()
	}
	if url == "" {
		url = "http://localhost:9093"
	}

	client := alerts.NewAlertmanagerClient(url)

	// Non-interactive output formats: fetch, filter, print.
	if opts.Output == "json" || opts.Output == "table" || opts.Output == "list" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		alertList, err := client.GetAlerts(ctx)
		if err != nil {
			return fmt.Errorf("failed to fetch alerts: %w", err)
		}
		filtered := alerts.ApplyFilter(alertList, alerts.FilterSpec{
			Severity:  opts.Severity,
			Source:    opts.Source,
			Namespace: opts.Namespace,
		})
		alerts.SortAlerts(filtered)
		if opts.Output == "json" {
			return outputJSON(filtered)
		}
		return outputTable(filtered)
	}

	// TUI mode.
	model := alertstui.NewModel(client, opts.Cluster, pf)
	if opts.Severity != "" {
		model.SetSeverity(opts.Severity)
	}
	if opts.Namespace != "" {
		model.SetNamespace(opts.Namespace)
	}
	if opts.Source != "" {
		model.SetSource(opts.Source)
	}

	// v2: alt-screen + mouse-mode are declared on the model's tea.View
	// (alertstui.Model.View), not as NewProgram options.
	p := tea.NewProgram(model)
	if _, err := p.Run(); err != nil {
		return fmt.Errorf("failed to run TUI: %w", err)
	}
	return nil
}

func outputJSON(alertList []alerts.Alert) error {
	data, err := json.MarshalIndent(alertList, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal alerts: %w", err)
	}
	fmt.Println(string(data))
	return nil
}

func outputTable(alertList []alerts.Alert) error {
	if len(alertList) == 0 {
		fmt.Println("No alerts found")
		return nil
	}

	// Print header
	fmt.Printf("%-40s %-10s %-20s %-10s\n", "Alert Name", "Severity", "Source", "Age")
	fmt.Println(strings.Repeat("-", 80))

	// Print alerts
	for _, a := range alertList {
		source := a.Labels["job"]
		if source == "" {
			source = a.Labels["namespace"]
		}
		if source == "" {
			source = a.AlertName
		}
		age := time.Since(a.StartsAt).Round(time.Minute)
		fmt.Printf("%-40s %-10s %-20s %-10s\n", a.AlertName, a.Severity, source, age)
	}

	fmt.Printf("\nTotal: %d alerts\n", len(alertList))
	return nil
}

// verifyRealmExists checks that the Keycloak realm backing an organization is
// actually there, so a wrong org name fails here with an explanation instead of
// as a bare 404 in the user's browser.
//
// Deliberately fails OPEN on anything that is not a definitive 404: a proxy, a
// captive portal, an offline resolver or a self-signed chain must not be able to
// block a login that would otherwise have worked. Only Keycloak explicitly
// saying "no such realm" stops us.
func verifyRealmExists(keycloakURL, realm, caCertPEM string) error {
	transport := &http.Transport{}
	if caCertPEM != "" {
		pool := x509.NewCertPool()
		if pool.AppendCertsFromPEM([]byte(caCertPEM)) {
			transport.TLSClientConfig = &tls.Config{RootCAs: pool}
		}
	}
	client := &http.Client{Timeout: 8 * time.Second, Transport: transport}

	url := fmt.Sprintf("%s/realms/%s/.well-known/openid-configuration",
		strings.TrimSuffix(keycloakURL, "/"), realm)
	resp, err := client.Get(url)
	if err != nil {
		return nil // unreachable / TLS problem — let the normal flow surface it
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		return nil
	}
	return fmt.Errorf(`organization %q does not exist on this cluster

Keycloak has no realm %q, so the browser would just show a 404.

`+"`kube-dc login`"+` wants the ORGANIZATION, which is not the same as the
Project you work in. Project backing namespaces are named <org>-<project>, so if you
work in something like "acme-web" the organization is usually "acme".

  - the Organization is the top-level identity boundary (the Keycloak realm)
  - the Project lives inside it and is selected AFTER login, with:
        kube-dc use
        kube-dc use <domain>/<org>/<project>

Check the organization name in the console, or with:
    kubectl get organizations -A`, realm, realm)
}
