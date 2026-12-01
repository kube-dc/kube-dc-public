package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/shalb/kube-dc/cli/internal/k8sapi"
	"github.com/spf13/cobra"
)

// The `kube-dc app` commands that list and operate apps (Application API,
// docs/prd/application-crd.md, section 6.2). Native API calls with the
// caller's token.

// appAPI is what the commands need from the API server (k8sapi.Client; a
// fake in the tests).
type appAPI interface {
	List(ctx context.Context, r k8sapi.Resource, namespace string) (*k8sapi.ObjectList, error)
	Get(ctx context.Context, r k8sapi.Resource, namespace, name string) (*k8sapi.Object, error)
	Patch(ctx context.Context, r k8sapi.Resource, namespace, name string, patch map[string]any) error
	PatchJSON(ctx context.Context, r k8sapi.Resource, namespace, name string, ops []map[string]any) error
	CreateGenerated(ctx context.Context, r k8sapi.Resource, namespace, generateName string, spec map[string]any) (*k8sapi.Object, error)
	DeleteUID(ctx context.Context, r k8sapi.Resource, namespace, name, uid string) error
	PodLog(ctx context.Context, namespace, pod string, tailLines int) (string, error)
	ServedResources(ctx context.Context, groupVersion string) ([]string, error)
}

// newAppAPI is replaced in tests.
var newAppAPI = func(ns string) (appAPI, string, error) {
	scope, err := resolveScope(ns)
	if err != nil {
		return nil, "", err
	}
	c, err := scope.k8s()
	return c, scope.Namespace, err
}

func appOperateCommands() []*cobra.Command {
	release := &cobra.Command{Use: "release", Short: "The release command of an app"}
	release.AddCommand(appSimple("retry <app>", "Run the release command again for the release waiting on it", appReleaseRetry))
	return []*cobra.Command{
		appListCmd(), appStatusCmd(), appWaitCmd(), appBuildsCmd(), appLogsCmd(),
		appRebuildCmd(), appSimple("cancel <build>", "Cancel a build (its record stays)", appCancel),
		appRollbackCmd(), appSimple("resume <app>", "End a rollback: deploy the newest release again", appResume),
		release,
		appSimple("pause <app>", "Pause builds and rollouts (the running version keeps serving)", func(ctx context.Context, a appAPI, ns, n string, w io.Writer) error {
			return appSuspend(ctx, a, ns, n, true, w)
		}),
		appSimple("unpause <app>", "Resume builds and rollouts", func(ctx context.Context, a appAPI, ns, n string, w io.Writer) error {
			return appSuspend(ctx, a, ns, n, false, w)
		}),
		appSimple("open <app>", "Print the app's address", appOpen),
		appDeleteCmd(),
	}
}

// ---- shared ----

func appStr(m map[string]any, path ...string) string {
	var v any = m
	for _, p := range path {
		mm, ok := v.(map[string]any)
		if !ok {
			return ""
		}
		v = mm[p]
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return fmt.Sprintf("%d", int64(x))
	case bool:
		return fmt.Sprintf("%t", x)
	}
	return ""
}

func appNum(m map[string]any, path ...string) int64 {
	var v any = m
	for _, p := range path {
		mm, ok := v.(map[string]any)
		if !ok {
			return 0
		}
		v = mm[p]
	}
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return 0
}

func appItems(m map[string]any, key string) []map[string]any {
	raw, _ := m[key].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, x := range raw {
		if mm, ok := x.(map[string]any); ok {
			out = append(out, mm)
		}
	}
	return out
}

func appCondition(o *k8sapi.Object, typ string) map[string]any {
	for _, c := range appItems(o.Status, "conditions") {
		if c["type"] == typ {
			return c
		}
	}
	return nil
}

// appFailed: Ready reasons that need the user, not time (section 6.8).
var appFailed = map[string]bool{"BuildFailed": true, "BuildHeld": true, "ReleaseFailed": true, "PinInvalid": true, "PinIncompatible": true,
	"SecretNotFound": true, "NameInUse": true, "HandoverRefused": true, "UnsupportedField": true, "NotBuildable": true, "NothingToBuild": true,
	"AppNotInstalled": true, "OrganizationNotAllowed": true, "RegistryNotFound": true, "PushSecretInvalid": true, "BranchNotFound": true,
	"CommitNotInBranch": true, "ApplyFailed": true, "PreviewInvalid": true, "PermissionMissing": true, "OrganizationSuspended": true,
	"ParentGone": true, "PreviewNotKept": true, "NotAProject": true, "PullRequestFromFork": true}

// appReady: Ready True for the current generation.
func appReady(o *k8sapi.Object) (ready bool, reason, message string) {
	c := appCondition(o, "Ready")
	if c == nil {
		return false, "", ""
	}
	obs := appNum(c, "observedGeneration")
	current := obs == 0 || obs >= o.Metadata.Generation
	return current && appStr(c, "status") == "True", appStr(c, "reason"), appStr(c, "message")
}

func appUIDTest(o *k8sapi.Object) map[string]any {
	return map[string]any{"op": "test", "path": "/metadata/uid", "value": o.Metadata.UID}
}

// errNoApplicationAPI: the installation does not serve the Application API.
var errNoApplicationAPI = errors.New("this installation does not run Applications (apps.kube-dc.com): deploy with plain manifests (a Deployment and a Service) or from your own GitHub Actions workflow, and operate them with kubectl")

// appUnavailable reports whether a 404 is the Application API missing
// rather than an object missing: the group version does not list
// applications, or the group version itself is not served (its discovery
// read is a 404). Another failed discovery read answers false (the 404
// stands).
func appUnavailable(ctx context.Context, a appAPI, err error) bool {
	unavailable, _ := appAvailability(ctx, a, err)
	return unavailable
}

// appAvailability answers appUnavailable and, when the discovery read
// itself failed (not a 404), that error: then neither answer is known.
func appAvailability(ctx context.Context, a appAPI, err error) (bool, error) {
	var apiErr *k8sapi.APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		return false, nil
	}
	served, derr := a.ServedResources(ctx, k8sapi.AppsGroupVersion)
	if derr != nil {
		var dErr *k8sapi.APIError
		if errors.As(derr, &dErr) && dErr.Status == http.StatusNotFound {
			return true, nil
		}
		return false, derr
	}
	for _, r := range served {
		if r == k8sapi.Applications.Plural {
			return false, nil
		}
	}
	return true, nil
}

func appNotApplication(ctx context.Context, a appAPI, n string, err error) error {
	unavailable, derr := appAvailability(ctx, a, err)
	if unavailable {
		return errNoApplicationAPI
	}
	if derr != nil {
		return fmt.Errorf("reading Application %s answered 404, and whether this installation runs Applications could not be read: try again: %w", n, derr)
	}
	var apiErr *k8sapi.APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		return fmt.Errorf("no Application %s in this project", n)
	}
	return err
}

func appGet(ctx context.Context, a appAPI, ns, n string) (*k8sapi.Object, error) {
	o, err := a.Get(ctx, k8sapi.Applications, ns, n)
	if err != nil {
		return nil, appNotApplication(ctx, a, n, err)
	}
	return o, nil
}

// appSimple: a command taking one name, run against the API.
func appSimple(use, short string, run func(ctx context.Context, a appAPI, ns, name string, w io.Writer) error) *cobra.Command {
	var ns string
	cmd := &cobra.Command{Use: use, Short: short, Args: cobra.ExactArgs(1), RunE: func(c *cobra.Command, args []string) error {
		a, namespace, err := newAppAPI(ns)
		if err != nil {
			return err
		}
		return run(c.Context(), a, namespace, args[0], c.OutOrStdout())
	}}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "Project namespace (default: the current context's)")
	return cmd
}

// ---- list ----

type appRow struct {
	Name    string `json:"name"`
	Phase   string `json:"phase,omitempty"`
	Source  string `json:"source,omitempty"`
	Release int64  `json:"release,omitempty"`
	Commit  string `json:"commit,omitempty"`
	URL     string `json:"url,omitempty"`
	Pinned  int64  `json:"pinned,omitempty"`
	Paused  bool   `json:"paused,omitempty"`
}

// appRows: Applications, not their generated previews.
func appRows(apps []k8sapi.Object) []appRow {
	rows := []appRow{} // JSON [] for none, not null
	for i := range apps {
		o := &apps[i]
		if appStr(o.Spec, "preview", "of", "name") != "" {
			continue
		}
		src := appStr(o.Spec, "source", "github", "repository")
		if src == "" {
			src = appStr(o.Spec, "source", "image", "reference")
		}
		rows = append(rows, appRow{Name: o.Metadata.Name, Phase: appStr(o.Status, "phase"), Source: src,
			Release: appNum(o.Status, "deployed", "release"), Commit: appShortSHA(appStr(o.Status, "deployed", "commit")), URL: appStr(o.Status, "url"),
			Pinned: appNum(o.Spec, "release", "pin", "release"), Paused: appStr(o.Spec, "suspend") == "true"})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}

func appShortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func appListCmd() *cobra.Command {
	var ns, output string
	cmd := &cobra.Command{Use: "list", Short: "The project's Applications", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			out, err := parseOutput(output)
			if err != nil {
				return err
			}
			a, namespace, err := newAppAPI(ns)
			if err != nil {
				return err
			}
			rows, err := appList(c.Context(), a, namespace)
			if err != nil {
				return err
			}
			if out != outTable {
				return printSerialized(out, rows)
			}
			return printAppRows(c.OutOrStdout(), rows)
		}}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "Project namespace (default: the current context's)")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table|json|yaml")
	return cmd
}

func appList(ctx context.Context, a appAPI, ns string) ([]appRow, error) {
	list, err := a.List(ctx, k8sapi.Applications, ns)
	if appUnavailable(ctx, a, err) {
		return nil, errNoApplicationAPI
	}
	if err != nil {
		return nil, err
	}
	return appRows(list.Items), nil
}

func printAppRows(w io.Writer, rows []appRow) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSTATUS\tRELEASE\tCOMMIT\tSOURCE\tURL")
	for _, r := range rows {
		status, release := r.Phase, ""
		if r.Release > 0 {
			release = fmt.Sprintf("%d", r.Release)
		}
		if r.Pinned > 0 {
			release += fmt.Sprintf(" (pinned %d)", r.Pinned)
		}
		if r.Paused {
			status += ", paused"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.Name, status, release, r.Commit, r.Source, r.URL)
	}
	return tw.Flush()
}

// ---- status and wait ----

func appStatusCmd() *cobra.Command {
	var ns, output string
	cmd := &cobra.Command{Use: "status <app>", Short: "An app's state in plain words: conditions, address, release, latest build", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			out, err := parseOutput(output)
			if err != nil {
				return err
			}
			a, namespace, err := newAppAPI(ns)
			if err != nil {
				return err
			}
			o, err := appGet(c.Context(), a, namespace, args[0])
			if err != nil {
				return err
			}
			if out != outTable {
				return printSerialized(out, o)
			}
			return printAppStatus(c.OutOrStdout(), o)
		}}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "Project namespace (default: the current context's)")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table|json|yaml")
	return cmd
}

// The conditions in the order of section 6.4.
var appSteps = [][2]string{{"SourceResolved", "Source"}, {"ImageRepositoryReady", "Registry"}, {"Built", "Build"}, {"Released", "Release"},
	{"Available", "Rollout"}, {"RoutePublished", "Address"}, {"Ready", "Ready"}}

func printAppStatus(w io.Writer, o *k8sapi.Object) error {
	ready, reason, message := appReady(o)
	state := "on its way"
	if ready {
		state = "ready"
	} else if appFailed[reason] {
		state = "needs attention"
	}
	fmt.Fprintf(w, "%s: %s (%s)\n", o.Metadata.Name, state, appStr(o.Status, "phase"))
	if message != "" {
		fmt.Fprintf(w, "  %s\n", message)
	}
	if u := appStr(o.Status, "url"); u != "" {
		fmt.Fprintf(w, "  address: %s\n", u)
	}
	if r := appNum(o.Status, "deployed", "release"); r > 0 {
		fmt.Fprintf(w, "  running release %d, commit %s\n", r, appShortSHA(appStr(o.Status, "deployed", "commit")))
	}
	if p := appNum(o.Spec, "release", "pin", "release"); p > 0 {
		fmt.Fprintf(w, "  pinned to release %d: `kube-dc app resume %s` deploys the newest again\n", p, o.Metadata.Name)
	}
	if appStr(o.Spec, "suspend") == "true" {
		fmt.Fprintf(w, "  paused: `kube-dc app unpause %s` resumes builds and rollouts\n", o.Metadata.Name)
	}
	if b := appStr(o.Status, "build", "latest", "name"); b != "" {
		fmt.Fprintf(w, "  latest build %s: %s\n", b, appStr(o.Status, "build", "latest", "phase"))
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, s := range appSteps {
		c := appCondition(o, s[0])
		if c == nil {
			continue
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", s[1], appStr(c, "status"), appStr(c, "reason"), appStr(c, "message"))
	}
	return tw.Flush()
}

func appWaitCmd() *cobra.Command {
	var ns string
	var timeout time.Duration
	cmd := &cobra.Command{Use: "wait <app>", Short: "Wait until the app is ready for its current spec (exits 1 when it needs attention)", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			a, namespace, err := newAppAPI(ns)
			if err != nil {
				return err
			}
			return appWait(c.Context(), a, namespace, args[0], timeout, 5*time.Second, c.OutOrStdout())
		}}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "Project namespace (default: the current context's)")
	cmd.Flags().DurationVar(&timeout, "timeout", 15*time.Minute, "How long to wait")
	return cmd
}

func appWait(ctx context.Context, a appAPI, ns, n string, timeout, every time.Duration, w io.Writer) error {
	end := time.Now().Add(timeout)
	last := ""
	for {
		o, err := appGet(ctx, a, ns, n)
		if err != nil {
			return err
		}
		ready, reason, message := appReady(o)
		if line := reason + ": " + message; line != last && reason != "" {
			fmt.Fprintln(w, line)
			last = line
		}
		if ready {
			fmt.Fprintf(w, "%s is ready\n", n)
			return nil
		}
		if appFailed[reason] {
			return fmt.Errorf("%s needs attention: %s", n, reason)
		}
		if time.Now().After(end) {
			return fmt.Errorf("%s not ready after %s", n, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(every):
		}
	}
}

// ---- builds and logs ----

func appBuildsOf(list *k8sapi.ObjectList, n string) []k8sapi.Object {
	var out []k8sapi.Object
	for _, b := range list.Items {
		// A build made by hand may carry no label: matched by its application.
		if appStr(b.Spec, "applicationRef", "name") == n {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Metadata.CreationTimestamp > out[j].Metadata.CreationTimestamp })
	return out
}

func appBuildsCmd() *cobra.Command {
	var ns, output string
	cmd := &cobra.Command{Use: "builds <app>", Short: "An app's builds, newest first", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			out, err := parseOutput(output)
			if err != nil {
				return err
			}
			a, namespace, err := newAppAPI(ns)
			if err != nil {
				return err
			}
			list, err := a.List(c.Context(), k8sapi.ApplicationBuilds, namespace)
			if err != nil {
				return err
			}
			builds := appBuildsOf(list, args[0])
			if out != outTable {
				return printSerialized(out, builds)
			}
			tw := tabwriter.NewWriter(c.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tREASON\tCOMMIT\tPHASE\tSTARTED\tMESSAGE")
			for _, b := range builds {
				commit := appStr(b.Status, "accepted", "commit")
				if commit == "" {
					commit = appStr(b.Spec, "commit")
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", b.Metadata.Name, appStr(b.Spec, "reason"), appShortSHA(commit), appStr(b.Status, "phase"), appStr(b.Status, "startTime"), appStr(b.Status, "message"))
			}
			return tw.Flush()
		}}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "Project namespace (default: the current context's)")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table|json|yaml")
	return cmd
}

func appLogsCmd() *cobra.Command {
	var ns, build string
	var tail int
	cmd := &cobra.Command{Use: "logs <app>", Short: "The latest build's log (or --build <name>); a finished build's pod is gone: its recorded tail", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			a, namespace, err := newAppAPI(ns)
			if err != nil {
				return err
			}
			return appBuildLog(c.Context(), a, namespace, args[0], build, tail, c.OutOrStdout())
		}}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "Project namespace (default: the current context's)")
	cmd.Flags().StringVar(&build, "build", "", "The build (default the app's latest)")
	cmd.Flags().IntVar(&tail, "tail", 200, "Lines")
	return cmd
}

func appBuildLog(ctx context.Context, a appAPI, ns, n, build string, tail int, w io.Writer) error {
	if build == "" {
		o, err := appGet(ctx, a, ns, n)
		if err != nil {
			return err
		}
		build = appStr(o.Status, "build", "latest", "name")
		if build == "" {
			return fmt.Errorf("%s has no build yet", n)
		}
	}
	b, err := a.Get(ctx, k8sapi.ApplicationBuilds, ns, build)
	if err != nil {
		return err
	}
	if appStr(b.Spec, "applicationRef", "name") != n {
		return fmt.Errorf("build %s is not a build of %s", build, n)
	}
	pod := appStr(b.Status, "pod", "name")
	if pod == "" {
		return fmt.Errorf("build %s has not started (%s)", build, appStr(b.Status, "phase"))
	}
	log, err := a.PodLog(ctx, ns, pod, tail)
	var apiErr *k8sapi.APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		if t := appStr(b.Status, "failure", "logTail"); t != "" {
			fmt.Fprintf(w, "(build pod %s is gone; the tail the build recorded)\n%s\n", pod, t)
			return nil
		}
		return fmt.Errorf("build pod %s is gone and no log tail was recorded", pod)
	}
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, log)
	return err
}

// ---- rebuild, cancel ----

func appRebuildCmd() *cobra.Command {
	var ns, commit string
	cmd := &cobra.Command{Use: "rebuild <app>", Short: "Build the branch head again (or --commit), and deploy it", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			a, namespace, err := newAppAPI(ns)
			if err != nil {
				return err
			}
			return appRebuild(c.Context(), a, namespace, args[0], commit, c.OutOrStdout())
		}}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "Project namespace (default: the current context's)")
	cmd.Flags().StringVar(&commit, "commit", "", "A commit of the branch (40 hexadecimal characters)")
	return cmd
}

func appRebuild(ctx context.Context, a appAPI, ns, n, commit string, w io.Writer) error {
	o, err := appGet(ctx, a, ns, n)
	if err != nil {
		return err
	}
	if appStr(o.Spec, "source", "github", "repository") == "" {
		return fmt.Errorf("%s runs an image; it has nothing to build", n)
	}
	if appStr(o.Spec, "preview", "of", "name") != "" {
		return fmt.Errorf("%s is a preview: it builds its pull request's head by itself", n)
	}
	spec := map[string]any{"applicationRef": map[string]any{"name": n, "uid": o.Metadata.UID}, "reason": "Manual"}
	if commit != "" {
		if len(commit) != 40 || strings.Trim(commit, "0123456789abcdef") != "" {
			return fmt.Errorf("--commit is 40 hexadecimal characters")
		}
		spec["commit"] = commit
	}
	gen := n
	if len(gen) > 50 {
		gen = gen[:50]
	}
	b, err := a.CreateGenerated(ctx, k8sapi.ApplicationBuilds, ns, gen+"-", spec)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "build %s asked for; `kube-dc app logs %s --build %s` follows it\n", b.Metadata.Name, n, b.Metadata.Name)
	return nil
}

var appBuildEnded = map[string]bool{"Succeeded": true, "Failed": true, "Cancelled": true, "Superseded": true, "Rejected": true}

func appCancel(ctx context.Context, a appAPI, ns, build string, w io.Writer) error {
	b, err := a.Get(ctx, k8sapi.ApplicationBuilds, ns, build)
	if err != nil {
		return err
	}
	if p := appStr(b.Status, "phase"); appBuildEnded[p] {
		return fmt.Errorf("build %s has ended (%s); nothing to cancel", build, p)
	}
	if err := a.PatchJSON(ctx, k8sapi.ApplicationBuilds, ns, build, []map[string]any{appUIDTest(b), {"op": "add", "path": "/spec/cancelled", "value": true}}); err != nil {
		return err
	}
	fmt.Fprintf(w, "build %s cancelled; the running version keeps serving\n", build)
	return nil
}

// ---- rollback, resume, release retry, pause ----

func appRollbackCmd() *cobra.Command {
	var ns string
	var to int64
	cmd := &cobra.Command{Use: "rollback <app>", Short: "Pin an earlier release (default the one before the running one) until resume", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			a, namespace, err := newAppAPI(ns)
			if err != nil {
				return err
			}
			return appRollback(c.Context(), a, namespace, args[0], to, c.OutOrStdout())
		}}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "Project namespace (default: the current context's)")
	cmd.Flags().Int64Var(&to, "to", 0, "The release number (kube-dc app status shows the running one)")
	return cmd
}

func appRollback(ctx context.Context, a appAPI, ns, n string, to int64, w io.Writer) error {
	o, err := appGet(ctx, a, ns, n)
	if err != nil {
		return err
	}
	deployed := appNum(o.Status, "deployed", "release")
	var kept []int64
	for _, r := range appItems(o.Status, "releases") {
		kept = append(kept, appNum(r, "number"))
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i] > kept[j] })
	target := to
	if target == 0 {
		for _, r := range kept {
			if deployed > 0 && r < deployed {
				target = r
				break
			}
		}
	}
	found := false
	for _, r := range kept {
		found = found || r == target
	}
	if target == 0 || !found {
		return fmt.Errorf("no %s of %s is kept (releases: %v)", map[bool]string{true: fmt.Sprintf("release %d", to), false: "earlier release"}[to != 0], n, kept)
	}
	if target == appNum(o.Spec, "release", "pin", "release") {
		return fmt.Errorf("%s is already pinned to release %d", n, target)
	}
	if target == deployed && appNum(o.Spec, "release", "pin", "release") == 0 {
		return fmt.Errorf("%s already runs release %d", n, target)
	}
	if _, ok := o.Spec["release"].(map[string]any); ok {
		err = a.PatchJSON(ctx, k8sapi.Applications, ns, n, []map[string]any{appUIDTest(o), {"op": "add", "path": "/spec/release/pin", "value": map[string]any{"release": target}}})
	} else {
		// No spec.release yet: a merge patch merges into one written in between (uid as the precondition).
		err = a.Patch(ctx, k8sapi.Applications, ns, n, map[string]any{"metadata": map[string]any{"uid": o.Metadata.UID}, "spec": map[string]any{"release": map[string]any{"pin": map[string]any{"release": target}}}})
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%s is pinned to release %d; new builds wait until `kube-dc app resume %s`. A rollback does not undo database migrations.\n", n, target, n)
	return nil
}

func appResume(ctx context.Context, a appAPI, ns, n string, w io.Writer) error {
	o, err := appGet(ctx, a, ns, n)
	if err != nil {
		return err
	}
	pin := appNum(o.Spec, "release", "pin", "release")
	if pin == 0 {
		return fmt.Errorf("%s is not rolled back; nothing to resume", n)
	}
	if err := a.PatchJSON(ctx, k8sapi.Applications, ns, n, []map[string]any{appUIDTest(o), {"op": "test", "path": "/spec/release/pin/release", "value": pin}, {"op": "remove", "path": "/spec/release/pin"}}); err != nil {
		return err
	}
	fmt.Fprintf(w, "%s deploys its newest release again\n", n)
	return nil
}

func appReleaseRetry(ctx context.Context, a appAPI, ns, n string, w io.Writer) error {
	o, err := appGet(ctx, a, ns, n)
	if err != nil {
		return err
	}
	if cmd, _ := o.Spec["run"].(map[string]any); cmd == nil || cmd["releaseCommand"] == nil {
		return fmt.Errorf("%s has no release command", n)
	}
	rel, ok := o.Spec["release"].(map[string]any)
	if !ok {
		err = a.Patch(ctx, k8sapi.Applications, ns, n, map[string]any{"metadata": map[string]any{"uid": o.Metadata.UID}, "spec": map[string]any{"release": map[string]any{"attempt": 1}}})
	} else {
		cur := appNum(o.Spec, "release", "attempt")
		ops := []map[string]any{appUIDTest(o)}
		if _, has := rel["attempt"]; has {
			ops = append(ops, map[string]any{"op": "test", "path": "/spec/release/attempt", "value": cur})
		}
		err = a.PatchJSON(ctx, k8sapi.Applications, ns, n, append(ops, map[string]any{"op": "add", "path": "/spec/release/attempt", "value": cur + 1}))
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "the release command of %s runs again\n", n)
	return nil
}

func appSuspend(ctx context.Context, a appAPI, ns, n string, on bool, w io.Writer) error {
	o, err := appGet(ctx, a, ns, n)
	if err != nil {
		return err
	}
	_, has := o.Spec["suspend"]
	switch {
	case on:
		err = a.PatchJSON(ctx, k8sapi.Applications, ns, n, []map[string]any{appUIDTest(o), {"op": "add", "path": "/spec/suspend", "value": true}})
	case has:
		err = a.PatchJSON(ctx, k8sapi.Applications, ns, n, []map[string]any{appUIDTest(o), {"op": "remove", "path": "/spec/suspend"}})
	}
	if err != nil {
		return err
	}
	if on {
		fmt.Fprintf(w, "%s is paused: no build or rollout starts; the running version keeps serving\n", n)
	} else {
		fmt.Fprintf(w, "builds and rollouts of %s resume\n", n)
	}
	return nil
}

func appOpen(ctx context.Context, a appAPI, ns, n string, w io.Writer) error {
	o, err := appGet(ctx, a, ns, n)
	if err != nil {
		return err
	}
	u := appStr(o.Status, "url")
	if !strings.HasPrefix(u, "https://") {
		return fmt.Errorf("%s has no address yet", n)
	}
	fmt.Fprintln(w, u)
	return nil
}

// ---- delete ----

func appDeleteCmd() *cobra.Command {
	var ns string
	var deleteVolume, yes bool
	cmd := &cobra.Command{Use: "delete <app>", Short: "Delete an Application with its Deployment, address, scheduled jobs and previews (its data volume only with --delete-volume)", Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			if !yes {
				return fmt.Errorf("deleting %s cannot be undone: pass --yes", args[0])
			}
			a, namespace, err := newAppAPI(ns)
			if err != nil {
				return err
			}
			return appDelete(c.Context(), a, namespace, args[0], deleteVolume, c.OutOrStdout())
		}}
	cmd.Flags().StringVarP(&ns, "namespace", "n", "", "Project namespace (default: the current context's)")
	cmd.Flags().BoolVar(&deleteVolume, "delete-volume", false, "Also delete the data volume <app>-data")
	cmd.Flags().BoolVar(&yes, "yes", false, "Confirm the delete")
	return cmd
}

func appDelete(ctx context.Context, a appAPI, ns, n string, deleteVolume bool, w io.Writer) error {
	o, err := appGet(ctx, a, ns, n)
	if err != nil {
		return err
	}
	if appStr(o.Spec, "preview", "of", "name") != "" {
		return fmt.Errorf("%s is a preview of %s: it is removed when its pull request closes or it expires", n, appStr(o.Spec, "preview", "of", "name"))
	}
	policy := appStr(o.Spec, "deletionPolicy", "volume")
	err = nil
	switch {
	case deleteVolume && policy != "Delete":
		err = a.PatchJSON(ctx, k8sapi.Applications, ns, n, []map[string]any{appUIDTest(o), {"op": "add", "path": "/spec/deletionPolicy", "value": map[string]any{"volume": "Delete"}}})
	case !deleteVolume:
		// The volume goes only when asked: a Delete policy set earlier is put
		// back to Retain, and the legacy finalizer, which a controller from
		// before 2026-11-24 reads as "delete the claim", is dropped.
		ops := []map[string]any{appUIDTest(o)}
		if policy == "Delete" {
			ops = append(ops, map[string]any{"op": "test", "path": "/spec/deletionPolicy/volume", "value": "Delete"},
				map[string]any{"op": "replace", "path": "/spec/deletionPolicy/volume", "value": "Retain"})
		}
		for i, f := range o.Metadata.Finalizers {
			if f == "apps.kube-dc.com/volume" {
				p := fmt.Sprintf("/metadata/finalizers/%d", i)
				ops = append(ops, map[string]any{"op": "test", "path": p, "value": f}, map[string]any{"op": "remove", "path": p})
				break
			}
		}
		if len(ops) > 1 {
			err = a.PatchJSON(ctx, k8sapi.Applications, ns, n, ops)
		}
	}
	if err != nil {
		return err
	}
	// Pinned to the object checked (a replaced one is not deleted unseen).
	if err := a.DeleteUID(ctx, k8sapi.Applications, ns, n, o.Metadata.UID); err != nil {
		return err
	}
	vol := ""
	run, _ := o.Spec["run"].(map[string]any)
	// The controller deletes the claim only for an app that carries its volume
	// finalizer (not a detached one, nor one it has not processed yet).
	managed := false
	for _, f := range o.Metadata.Finalizers {
		managed = managed || f == "apps.kube-dc.com/data-volume" || f == "apps.kube-dc.com/volume"
	}
	// Not a detaching app, nor one refused for a claim that is not its own.
	ready := appCondition(o, "Ready")
	foreign := false
	if r, _ := ready["reason"].(string); r == "NameInUse" && strings.Contains(fmt.Sprint(ready["message"]), n+"-data") {
		managed, foreign = false, true
	}
	detaching, _ := o.Spec["detach"].(bool)
	if detaching {
		managed = false
	}
	if _, ok := run["volume"]; ok || managed {
		switch {
		case deleteVolume && managed:
			vol = fmt.Sprintf(" Volume %s-data goes with it.", n)
		case deleteVolume && foreign:
			vol = fmt.Sprintf(" Volume %s-data is kept: it is not this app's claim (it existed before the app); delete it yourself only if you no longer need its data.", n)
		case deleteVolume && detaching:
			vol = fmt.Sprintf(" Volume %s-data is kept: the app is being detached, and its Deployment still mounts the claim.", n)
		case deleteVolume:
			vol = fmt.Sprintf(" Volume %s-data is kept: the platform does not manage it for this app yet; delete it with `kubectl delete pvc %s-data`.", n, n)
		default:
			vol = fmt.Sprintf(" Volume %s-data is kept with its data.", n)
		}
	}
	fmt.Fprintf(w, "Application %s is being deleted with its Deployment, address, scheduled jobs and previews.%s Registry images are kept.\n", n, vol)
	return nil
}
