package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/pkg/credential"
	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/util/validation"
)

func registryCmd() *cobra.Command {
	parent := &cobra.Command{Use: "registry", Short: "Use a managed container registry"}
	var namespace, expected, caPath string
	login := &cobra.Command{
		Use: "login <registry>", Short: "Sign Docker in to a managed registry in your Project",
		Long:    "Use your current tenant sign-in to log Docker in for 15 minutes. Docker receives the password through stdin. Configure a Docker credential helper first to avoid storing it in config.json.",
		Example: "  kube-dc registry login images\n  kube-dc registry login images --namespace acme-web --expect-host images-acme-web.example.com",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(validation.IsDNS1123Label(args[0])) != 0 || (cmd.Flags().Changed("namespace") && len(validation.IsDNS1123Label(namespace)) != 0) || (cmd.Flags().Changed("expect-host") && !backend.RegistryHost(expected)) {
				return errors.New("invalid registry name, namespace or expected host")
			}
			cmd.SilenceUsage = true
			docker, err := exec.LookPath("docker")
			if err != nil {
				return errors.New("the Docker CLI is required for registry login")
			}
			ca := ""
			if caPath != "" {
				ca, err = readLoginCA(caPath)
				if err != nil {
					return errors.New("could not read backend CA bundle")
				}
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Minute)
			defer cancel()
			scope, err := resolveScopeWithCredentialLoad(namespace, func(provider *credential.Provider, server, realm string) (*config.Credentials, error) {
				if realm == "master" || realm == "sso" || len(validation.IsDNS1123Label(realm)) != 0 {
					return nil, errors.New("select a tenant Project with kube-dc use")
				}
				return provider.LoadAndRefreshVerified(ctx, server, realm)
			})
			if err != nil {
				return err
			}
			if len(validation.IsDNS1123Subdomain(scope.Domain)) != 0 || !registryProject(scope.Realm, scope.Namespace) {
				return errors.New("select a Project in your current Organization")
			}
			client, err := backend.New(scope.Domain, scope.AccessToken, ca, false)
			if err != nil {
				return err
			}
			return client.RegistryLogin(ctx, scope.Namespace, args[0], expected, func(host string, password io.Reader) error {
				return loginDocker(ctx, docker, host, password, cmd.OutOrStdout())
			})
		},
	}
	login.Flags().StringVar(&namespace, "namespace", "", "Project namespace (defaults to the current Project)")
	login.Flags().StringVar(&expected, "expect-host", "", "Require this exact registry host before invoking Docker")
	login.Flags().StringVar(&caPath, "backend-ca-cert", "", "PEM CA bundle for the backend HTTPS gateway")
	parent.AddCommand(login)
	return parent
}

func loginDocker(ctx context.Context, docker, host string, password io.Reader, out io.Writer) error {
	// Never invoke a shell or relay Docker or credential-helper diagnostics.
	cmd := exec.CommandContext(ctx, docker, "login", host, "--username", "kube-dc", "--password-stdin")
	cmd.Stdin = password
	if err := cmd.Run(); err != nil {
		return errors.New("Docker login failed, check Docker, the registry certificate and your credential helper")
	}
	_, err := fmt.Fprintf(out, "Docker signed in to %s. Run kube-dc registry login again when access expires.\n", host)
	return err
}

func registryProject(realm, namespace string) bool {
	project, found := strings.CutPrefix(namespace, realm+"-")
	return found && len(validation.IsDNS1123Label(project)) == 0 && len(validation.IsDNS1123Label(namespace)) == 0
}
