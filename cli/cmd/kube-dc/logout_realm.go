package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/config"
	"github.com/shalb/kube-dc/cli/internal/kubeconfig"
)

// Exit codes of kube-dc logout --realm (DT1.33). 5 and 6 mean the same as for
// kube-dc session.
const (
	exitLogoutRetryable  = exitSessionRetryable // the lock stayed busy; nothing was removed
	exitLogoutReplaced   = exitSessionReplaced  // another login's sign-in is there now; kept
	exitLogoutIncomplete = 8                    // something of the sign-in may be left
)

// runRealmLogout removes the sign-in of one realm of one server, and with
// removeContexts its contexts. It makes no network request.
func runRealmLogout(out io.Writer, server, realm string, removeContexts bool) error {
	server, err := logoutServer(server)
	if err != nil {
		return err
	}
	credMgr, err := config.NewCredentialsManager()
	if err != nil {
		return fmt.Errorf("failed to initialize credentials manager: %w", err)
	}
	// Runs once the record is gone, still under its lock (SignOutRealm).
	var contexts, contextsLeft []string
	finish := func() {
		// A kubeconfig that cannot be read does not keep the sign-in.
		var cfg *kubeconfig.Config
		kubeMgr, err := kubeconfig.NewManager()
		if err == nil {
			cfg, err = kubeMgr.Load()
		}
		if err != nil {
			contextsLeft = append(contextsLeft, fmt.Sprintf("the kubeconfig could not be checked: %v", err))
			return
		}
		names, unpinned := realmContexts(cfg, server, realm)
		if removeContexts {
			if err := kubeMgr.RemoveContexts(names...); err != nil {
				contextsLeft = append(contextsLeft, fmt.Sprintf("the contexts in %s: %v", kubeMgr.Path(), err))
				return
			}
			contexts = names
		}
		// A context from before contexts named their realm is served by the
		// server's only sign-in, whoever's that is. With one realm fewer that
		// can now be another realm's, for a context of any realm.
		other, err := credMgr.LoadForRealm(server, "")
		if err != nil || other.Realm == "" {
			// None is left to serve them. A renamed one may still be a
			// context this was asked to remove.
			var unknown []string
			for name, of := range unpinned {
				if of == "" && removeContexts {
					unknown = append(unknown, name)
				}
			}
			if len(unknown) > 0 {
				sort.Strings(unknown)
				contextsLeft = append(contextsLeft, "contexts that do not say which realm they are for: "+strings.Join(unknown, ", "))
			}
			return
		}
		var wrong []string
		for name, of := range unpinned {
			if of != other.Realm && !slices.Contains(contexts, name) {
				wrong = append(wrong, name)
			}
		}
		if len(wrong) > 0 {
			sort.Strings(wrong)
			contextsLeft = append(contextsLeft, fmt.Sprintf(
				"contexts that name no realm and now use the sign-in of realm %q (delete them, or log in to their Organization again): %s",
				other.Realm, strings.Join(wrong, ", ")))
		}
	}

	removed, left, err := credMgr.SignOutRealm(server, realm, finish)
	switch {
	case errors.Is(err, config.ErrLockBusy):
		return &exitCodeError{code: exitLogoutRetryable, msg: "kube-dc logout: another kube-dc process is still using this sign-in; nothing was removed. Try again; if a kube-dc or kubectl command is suspended, resume or stop it first"}
	case errors.Is(err, config.ErrReplaced):
		return &exitCodeError{code: exitLogoutReplaced, msg: fmt.Sprintf("kube-dc logout: another login to %s realm %s was stored meanwhile and was kept. Run the logout again to remove it", server, realm)}
	case err != nil:
		return fmt.Errorf("kube-dc logout: nothing was removed: %w", err)
	}
	if len(contexts) > 0 {
		fmt.Fprintf(out, "Removed kubeconfig contexts: %s\n", strings.Join(contexts, ", "))
	}
	if left = append(left, contextsLeft...); len(left) > 0 {
		return &exitCodeError{code: exitLogoutIncomplete, msg: fmt.Sprintf(
			"kube-dc logout: the cleanup for %s realm %s is incomplete. Left:\n  - %s", server, realm, strings.Join(left, "\n  - "))}
	}
	if !removed {
		fmt.Fprintf(out, "No stored sign-in for %s realm %s.\n", server, realm)
		return nil
	}
	fmt.Fprintf(out, "Removed the sign-in for %s realm %s.\n", server, realm)
	return nil
}

// realmContexts returns the contexts whose credential plugin uses the sign-in of
// (server, realm), whatever the person renamed them to. One that reaches
// another server with that sign-in is not among them. unpinned is every
// context of the server whose plugin arguments name no realm (written by an
// older kube-dc login), with the realm its own name says it is for, or "" when
// the person renamed it.
func realmContexts(cfg *kubeconfig.Config, server, realm string) (names []string, unpinned map[string]string) {
	plugins := map[string]*kubeconfig.ExecConfig{}
	for _, u := range cfg.Users {
		if u.User.Exec != nil && kubeconfig.IsKubeDCExecCommand(u.User.Exec.Command) {
			plugins[u.Name] = u.User.Exec
		}
	}
	servers := map[string]string{}
	for _, c := range cfg.Clusters {
		servers[c.Name] = c.Cluster.Server
	}
	unpinned = map[string]string{}
	for _, c := range cfg.Contexts {
		plugin := plugins[c.Context.User]
		if plugin == nil || execArg(plugin.Args, "--server") != server {
			continue
		}
		of := execArg(plugin.Args, "--realm")
		if of == "" {
			if strings.HasPrefix(c.Name, "kube-dc/") {
				of = realmFromContext(c.Name)
			}
			unpinned[c.Name] = of
		}
		if of == realm && servers[c.Context.Cluster] == server {
			names = append(names, c.Name)
		}
	}
	return names, unpinned
}

// execArg returns the value of flag in args, written as two arguments (as
// kube-dc login does) or as flag=value. The last one counts, as when the plugin
// itself reads them.
func execArg(args []string, flag string) (value string) {
	for i := 0; i < len(args); i++ {
		if v, ok := strings.CutPrefix(args[i], flag+"="); ok {
			value = v
		} else if args[i] == flag && i+1 < len(args) {
			i++
			value = args[i]
		}
	}
	return value
}
