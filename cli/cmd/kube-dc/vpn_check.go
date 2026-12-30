package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/shalb/kube-dc/cli/internal/backend"
	"github.com/shalb/kube-dc/cli/internal/vpn/check"
	"github.com/shalb/kube-dc/cli/internal/vpn/connect"
	"github.com/shalb/kube-dc/cli/internal/vpn/service"
	"github.com/shalb/kube-dc/cli/internal/vpn/tunnel"
)

func vpnCheckCmd() *cobra.Command {
	var f sessionFlags
	var org string
	cmd := &cobra.Command{
		Use:   "check [gateway]",
		Short: "Say what of the VPN works on this computer and what is in the way",
		Long: `Looks at the VPN service, your sign-in, the gateway and the networks of this
computer and, while the VPN is on, at the gateway's answers and Project names.
It needs no administrator rights and changes nothing, except that it renews
your sign-in when needed, as every command does.

The report has no key and no token, and of your other networks only those that
clash with the VPN, so you can send it to support.

The exit code is 1 when something is in the way.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			if f.output != "" && f.output != "json" {
				return errors.New("-o json is the only output format besides text")
			}
			// From here on: an interrupt must not end the process in the
			// middle of a renewal of the sign-in.
			ctx, stop := vmSSHContext(cmd.Context())
			defer stop()
			account, err := vpnAccountOf(cmd, f, org)
			var usage *vpnUsageError
			if errors.As(err, &usage) {
				return err
			}
			c := &check.Checker{
				Service: service.Installed, Server: account.server, Organization: account.organization,
				Running: func() (*connect.Running, error) {
					path, err := vpnFolder()
					if err != nil {
						return nil, err
					}
					return connect.FindRunning(path)
				},
				Networks: vpnNetworks, WayTo: service.WayTo, Ask: service.Ask, Names: vpnNames, Unsupported: !service.Supported,
			}
			if err != nil {
				c.SignIn = accountError(err)
				if f.server != "" {
					c.Server, c.Organization = f.server, f.realm
				}
			} else {
				var client *backend.Client
				c.Token = func() (err error) {
					client, err = account.client(context.WithoutCancel(cmd.Context()))
					return err
				}
				c.Gateways = func(ctx context.Context) ([]backend.VPNGateway, error) {
					return client.VPNGateways(ctx, account.organization)
				}
			}
			if len(args) == 1 {
				c.Gateway = args[0]
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r := c.Run(ctx)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := writeVPNCheck(cmd.OutOrStdout(), r, f.output == "json"); err != nil {
				return err
			}
			if !r.OK {
				// The report says it.
				return &exitCodeError{code: 1}
			}
			return nil
		},
	}
	f.registerOptional(cmd)
	cmd.Flags().Lookup("expect-generation").Usage = "Refuse unless the stored sign-in is this login generation"
	cmd.Flags().StringVar(&org, "org", "", "Organization (default: current context's Organization)")
	return cmd
}

func writeVPNCheck(out io.Writer, r check.Report, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(out).Encode(r)
	}
	mark := map[string]string{check.OK: "ok     ", check.Problem: "PROBLEM", check.Skipped: "-      "}
	for _, l := range r.Checks {
		if _, err := fmt.Fprintf(out, "%s  %s\n", mark[l.Result], l.Message); err != nil {
			return err
		}
		if l.Help != "" {
			fmt.Fprintf(out, "         %s\n", l.Help)
		}
	}
	return nil
}

func vpnNetworks(ctx context.Context, except string) (tunnel.Networks, error) {
	sys, err := service.NewSystem()
	if err != nil {
		return tunnel.Networks{}, err
	}
	return sys.Networks(ctx, except)
}

func vpnNamesHelp() string {
	if runtime.GOOS == "windows" {
		return "Use addresses. A policy of this computer's administrator says which name servers are asked."
	}
	return "Use addresses, or let systemd-resolved resolve names on this computer."
}

// vpnNames is service.NamesHere in the report's words.
func vpnNames(ctx context.Context, link string, server netip.Addr, zones []string) error {
	err := service.NamesHere(ctx, link, server, zones)
	switch {
	case errors.Is(err, service.ErrNoNames):
		return &check.NamesError{Code: check.CodeNamesUnavailable, Help: vpnNamesHelp(),
			Message: "Project names do not work: this computer cannot ask the VPN for some names only."}
	case errors.Is(err, service.ErrNamesTaken):
		return &check.NamesError{Code: check.CodeNamesTaken, Help: "Turn the other VPN off, or use addresses.",
			Message: "Another connection of this computer, such as another VPN, has the same Project names."}
	case errors.Is(err, service.ErrNamesLost):
		return &check.NamesError{Code: check.CodeNamesLost, Help: "Turn the VPN off and on.",
			Message: "Another program of this computer has changed its name servers, and Project names no longer go through the VPN."}
	}
	return err
}
