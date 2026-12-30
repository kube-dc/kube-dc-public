package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/kubeconfig"
)

// How `kube-dc login` ends when it is asked to stop (DT1.09).
//
// A login stores two things once the identity provider has issued its tokens:
// the sign-in (~/.kube-dc/credentials/) and every context it writes (the
// kubeconfig, in one save). Each file is replaced in one step
// (internal/atomicfile), so neither is ever left empty or half-written. A stop
// is handled so that the two stay together:
//
//   - Before the save starts, Ctrl+C, SIGTERM or SIGHUP (unless the process
//     was started ignoring it, as under nohup) ends the login at once
//     with exit code 130 (exitLoginStopped). Nothing was stored, so the
//     previous sign-in and kubeconfig are as they were. This covers every
//     prompt, the browser or device-code wait, and the moment after the tokens
//     arrived.
//   - During the save the stop waits. The save is two local file writes: it
//     ends in milliseconds, not on the network.
//   - When the save has ended, a stop that came during it, or any later one,
//     ends the login at once: exit 0 when the sign-in and all its contexts
//     were stored, 1 when the save failed (its error is printed).
//
// So the exit code of a stopped login says what it stored: 130 nothing, 0
// everything. SIGKILL, and on Windows a program that ends kube-dc with
// TerminateProcess, cannot be caught; there the files are still each the old
// one or the complete new one, and the sign-in may be stored without the
// contexts.

// exitLoginStopped is the exit code of a login stopped by Ctrl+C, SIGTERM or
// SIGHUP before it stored anything: the shell's code for Ctrl+C, and the code
// this CLI's other stopped commands use.
const exitLoginStopped = 130

// loginStopSignals are the stops a login holds back during its save. SIGHUP is
// a closed terminal window, which a person does not mean as "leave my
// kubeconfig behind the sign-in". A signal the process was started ignoring
// (SIGHUP under nohup) stays ignored: taking it over would make the login end
// where it used to carry on.
func loginStopSignals() []os.Signal {
	var out []os.Signal
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(sig) {
			out = append(out, sig)
		}
	}
	return out
}

type loginPhase int

const (
	beforeSave loginPhase = iota
	saving
	saved
)

// loginGuard decides what a stop does at each phase of a login.
type loginGuard struct {
	mu        sync.Mutex
	phase     loginPhase
	stopAsked bool  // a stop came during the save
	saveErr   error // the save's result, once phase is saved

	// exit and stderr are os.Exit and os.Stderr; unit tests replace them.
	exit   func(code int)
	stderr io.Writer
}

// startLoginGuard takes over Ctrl+C, SIGTERM and SIGHUP for the rest of the
// process. It is started before the login prompts for anything.
func startLoginGuard() *loginGuard {
	g := &loginGuard{exit: os.Exit, stderr: os.Stderr}
	signals := make(chan os.Signal, 1)
	if sigs := loginStopSignals(); len(sigs) > 0 {
		signal.Notify(signals, sigs...)
	}
	go func() {
		for range signals {
			g.stop()
		}
	}()
	return g
}

// stop is what a stop signal does.
func (g *loginGuard) stop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch g.phase {
	case beforeSave:
		// The lock stays held while the process exits, so a save cannot
		// start in the meantime.
		fmt.Fprintln(g.stderr, "\nkube-dc: login stopped; nothing was stored")
		g.exit(exitLoginStopped)
	case saving:
		g.stopAsked = true
	case saved:
		g.finishStopped()
	}
}

// finishStopped ends a login whose save has ended. The caller holds mu.
func (g *loginGuard) finishStopped() {
	if g.saveErr != nil {
		fmt.Fprintf(g.stderr, "\nkube-dc: login stopped: %v\n", g.saveErr)
		g.exit(1)
		return
	}
	fmt.Fprintln(g.stderr, "\nkube-dc: login stopped after the sign-in and its contexts were stored")
	g.exit(0)
}

// save runs store, which writes everything the login keeps, with stops held
// back until it returns. It runs store at most once.
func (g *loginGuard) save(store func() error) error {
	g.mu.Lock()
	g.phase = saving
	g.mu.Unlock()

	err := store()

	g.mu.Lock()
	defer g.mu.Unlock()
	g.phase = saved
	g.saveErr = err
	if g.stopAsked {
		g.finishStopped()
	}
	return err
}

// storeLogin stores a login's sign-in and then all of its contexts, under g.
// contexts may be empty (an Organization with no Project): then only the
// sign-in is stored and the kubeconfig is not touched.
func storeLogin(g *loginGuard, credMgr *config.CredentialsManager, creds *config.Credentials, kubeMgr *kubeconfig.Manager, contexts []kubeconfig.AddContextParams) error {
	// Wait for a refresh of this sign-in that is in flight before the save
	// starts, as Store does, so that a stop during that wait (up to
	// CredentialsManager.LockWait) still ends the login at once. Like Store,
	// the login goes ahead without the lock when it cannot be taken, unless
	// the sign-in it replaces is desktop-shared.
	release, lockErr := credMgr.Lock(creds)
	if lockErr != nil && !credMgr.MayProceedUnlocked(creds) {
		return fmt.Errorf("cannot replace the sign-in that Kube-DC Desktop shares, so nothing was stored (%w); if a kube-dc or kubectl command is suspended, resume or stop it, then log in again", lockErr)
	}
	return g.save(func() error {
		// The lock is held until the contexts are written too, so that a
		// logout of this realm that also removes its contexts comes wholly
		// before this login or wholly after it.
		if lockErr == nil {
			defer release()
		}
		if err := credMgr.SaveLogin(creds, lockErr == nil); err != nil {
			return fmt.Errorf("failed to save credentials: %w", err)
		}
		if err := kubeMgr.AddKubeDCContexts(contexts); err != nil {
			return fmt.Errorf("the sign-in was stored, but the kubeconfig %s could not be written: %w", kubeMgr.Path(), err)
		}
		return nil
	})
}
