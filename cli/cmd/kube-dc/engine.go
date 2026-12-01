// `kube-dc engine` serves the engine protocol on standard input and output.
// It is the machine interface front ends drive: the desktop app, the terminal
// installer and agent adapters. The protocol is defined in
// internal/engine/protocol and spoken by internal/engine/server.

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/setupdemo"
	"github.com/shalb/kube-dc/cli/internal/engine/demo"
	"github.com/shalb/kube-dc/cli/internal/engine/draft"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/shalb/kube-dc/cli/internal/engine/server"
	"github.com/spf13/cobra"
)

// commit is the source commit of the build, set with -ldflags like version.
var commit string

func engineCmd() *cobra.Command {
	var scenario string
	var pace time.Duration
	cmd := &cobra.Command{
		Use:    "engine",
		Short:  "Serve the engine protocol on standard input and output",
		Hidden: true,
		Long: `Serve the Kube-DC engine protocol on standard input and output.

This is the machine interface used by front ends: the desktop app, the
terminal installer and agent adapters. It is not meant to be typed at.

The protocol is JSON-RPC 2.0, one message per line. The engine writes
engine.hello first, then answers requests until it reads engine.shutdown or
standard input ends. Only protocol messages are written to standard output;
diagnostics go to standard error. The engine opens no network port: over SSH
it is the same two streams.

With --demo the engine serves one of the scenarios of
"kube-dc bootstrap setup demo" (success, blocked, failed or stopped) with
synthetic data and changes nothing. Its clock and IDs are its own, so the
same requests always get the same answers.`,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			if out == io.Writer(os.Stdout) {
				protocolOut, release := reserveStdout()
				defer release()
				out = protocolOut
			}
			if scenario == "" {
				if cmd.Flags().Changed("demo-pace") {
					return errors.New("--demo-pace needs --demo")
				}
				return runEngine(cmd.Context(), cmd.InOrStdin(), out, cmd.ErrOrStderr(), engineLive())
			}
			if pace < 0 {
				return errors.New("--demo-pace must not be negative")
			}
			backend, err := demo.New(demo.Options{Scenario: scenario, Pace: pace})
			if err != nil {
				return err
			}
			defer backend.Close()
			return runEngine(cmd.Context(), cmd.InOrStdin(), out, cmd.ErrOrStderr(), engineDemo(backend))
		},
	}
	cmd.Flags().StringVar(&scenario, "demo", "", "Serve a demo scenario with synthetic data: "+strings.Join(setupdemo.Scenarios, ", "))
	cmd.Flags().DurationVar(&pace, "demo-pace", 0, "Real time a demo run waits before each step, to watch it")
	return cmd
}

// engineLive is the engine that works on real systems.
func engineLive() server.Options {
	return server.Options{
		Engine:  protocol.EngineInfo{Version: version, Commit: commit, Mode: protocol.ModeLive},
		Backend: draft.Backend{},
	}
}

// engineDemo serves a demo scenario. Its events are stamped with the
// scenario's own clock.
func engineDemo(b *demo.Backend) server.Options {
	return server.Options{
		Engine:  protocol.EngineInfo{Version: version, Commit: commit, Mode: protocol.ModeDemo, Scenario: b.Scenario()},
		Backend: b,
		Now:     b.Now,
	}
}

// reserveStdout keeps the process's real standard output for the protocol and
// points os.Stdout at standard error until release is called, so that a stray
// print in any package, or a child process started with os.Stdout, cannot put
// a line on the protocol stream that is not a message.
func reserveStdout() (protocolOut *os.File, release func()) {
	protocolOut = os.Stdout
	os.Stdout = os.Stderr
	return protocolOut, func() { os.Stdout = protocolOut }
}

// runEngine serves one connection on the given streams. In a live engine the
// draft and its hosts are served by the install form's service layer, the one
// the terminal installer uses; every other request outside the engine
// namespace is answered with "unsupported", naming the work package that
// brings it. A demo engine also serves checks, discovery, the plan and runs.
func runEngine(ctx context.Context, in io.Reader, out, diagnostics io.Writer, o server.Options) error {
	o.Log = diagnostics
	srv, err := server.New(o)
	if err != nil {
		return err
	}
	// A front end that goes away must not kill the engine half way through
	// winding down. By default a Go program that writes to a closed standard
	// output dies of SIGPIPE; once the signal is asked for, the write fails
	// instead and Serve returns that failure. Nothing reads the channel. The
	// signal is not set to "ignore", which the commands the engine starts
	// would inherit.
	brokenPipe := make(chan os.Signal, 1)
	signal.Notify(brokenPipe, syscall.SIGPIPE)
	defer signal.Stop(brokenPipe)

	// A signal ends the connection the way a closed input does: requests in
	// flight are cancelled before the process exits. A second signal is not
	// caught, so it stops an engine that is slow to wind down.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		stop()
	}()
	err = srv.Serve(ctx, in, out)
	if err != nil && ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return &exitCodeError{code: 130, msg: "engine stopped by a signal"}
	}
	return err
}
