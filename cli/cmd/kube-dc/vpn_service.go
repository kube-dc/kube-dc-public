package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/shalb/kube-dc/cli/internal/vpn/service"
	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

func vpnServiceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "service",
		Short: "Set up the part of the VPN that needs administrator rights",
		Long: `kube-dc vpn connect runs as you. Making a network interface needs
administrator rights, so a small service does only that. Install it once:

  ` + tunnel.InstallCommand() + `

The service has no sign-in and talks to no cloud. It takes a tunnel only from
the person working at this computer, sends only private addresses and Project
names into it, lets nobody connect to this computer through it, and removes
it when kube-dc vpn connect ends.`,
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "install",
			Short: "Install or update the VPN service (needs administrator rights)",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				cmd.SilenceUsage = true
				if err := service.Install(); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), "The VPN service is installed. Connect with: kube-dc vpn connect")
				return nil
			},
		},
		&cobra.Command{
			Use:   "uninstall",
			Short: "Remove the VPN service (needs administrator rights)",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				cmd.SilenceUsage = true
				if err := service.Uninstall(); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), "The VPN service is removed.")
				return nil
			},
		},
		vpnServiceStatusCmd(),
		&cobra.Command{
			Use:    "run",
			Short:  "Run the VPN service (the system starts it)",
			Hidden: true,
			Args:   cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				cmd.SilenceUsage = true
				return service.Run(cmd.Context())
			},
		},
	)
	return cmd
}

// vpnServiceState is the JSON of kube-dc vpn service status.
type vpnServiceState struct {
	APIVersion string `json:"apiVersion" yaml:"apiVersion"`
	Kind       string `json:"kind" yaml:"kind"`
	Installed  bool   `json:"installed" yaml:"installed"`
	// Current is true when this kube-dc and the service understand each
	// other. When it is false, installing the service again helps.
	Current bool   `json:"current" yaml:"current"`
	Message string `json:"message,omitempty" yaml:"message,omitempty"`
}

func vpnServiceStatusCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Say whether the VPN service is installed and fits this kube-dc",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			out, err := parseOutput(output)
			if err != nil {
				return err
			}
			ctx, cancel := ctxWithTimeout()
			defer cancel()
			installed, version, err := service.Installed(ctx)
			var refused *tunnel.Error
			if errors.As(err, &refused) {
				// It answers, though not for this person now.
				err = nil
			}
			st := vpnServiceState{APIVersion: "vpn.kube-dc.com/v1", Kind: "VPNService", Installed: installed, Current: version == tunnel.Version}
			switch {
			case !installed:
				st.Message = "The VPN service is not installed."
			case err != nil:
				st.Message = fmt.Sprintf("The VPN service does not answer: %v.", err)
			case !st.Current:
				st.Message = "The VPN service is of another kube-dc version. Install it again."
			default:
				st.Message = "The VPN service is installed."
			}
			if out != outTable {
				return printSerialized(out, st)
			}
			fmt.Fprintln(cmd.OutOrStdout(), st.Message)
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table|json|yaml")
	return cmd
}
