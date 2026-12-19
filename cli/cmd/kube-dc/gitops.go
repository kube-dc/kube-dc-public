package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"time"

	"github.com/shalb/kube-dc/cli/internal/k8sapi"
	"github.com/spf13/cobra"
)

var projectSyncs = k8sapi.Resource{GroupVersion: "gitops.kube-dc.com/v1alpha1", Plural: "projectsyncs", Kind: "ProjectSync"}

func gitOpsCmd() *cobra.Command {
	root := &cobra.Command{Use: "gitops", Short: "Inspect Project syncs and control reconciliation"}
	var ns, revision, preview string
	var timeout time.Duration
	root.PersistentFlags().StringVarP(&ns, "namespace", "n", "", "Project namespace")
	for _, action := range []string{"list", "status", "preview", "approve", "pause", "resume", "reconcile", "wait"} {
		cmd := &cobra.Command{Use: action + " <sync>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			a, n, err := newAppAPI(ns)
			if err != nil {
				return err
			}
			ctx, w := cmd.Context(), cmd.OutOrStdout()
			if action == "list" {
				rows, err := a.List(ctx, projectSyncs, n)
				if err != nil {
					return err
				}
				return json.NewEncoder(w).Encode(rows)
			}
			if action == "wait" {
				ctx, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				return waitGitOps(ctx, a, n, args[0], revision, 3*time.Second, w)
			}
			return operateGitOps(ctx, a, n, args[0], action, preview, w)
		}}
		switch action {
		case "list":
			cmd.Use = "list"
			cmd.Args = cobra.NoArgs
		case "approve", "resume":
			cmd.Flags().StringVar(&preview, "preview", "", "Exact sha256 preview fingerprint to approve")
			_ = cmd.MarkFlagRequired("preview")
		case "wait":
			cmd.Flags().StringVar(&revision, "revision", "", "Full commit SHA to wait for")
			cmd.Flags().DurationVar(&timeout, "timeout", 15*time.Minute, "Maximum wait")
		}
		root.AddCommand(cmd)
	}
	var apps bool
	validate := &cobra.Command{Use: "validate DIRECTORY", Short: "Check a local directory with the matching project-gitops executable", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if ns == "" {
			return errors.New("validation requires an explicit --namespace")
		}
		flags := []string{"validate", "--namespace", ns}
		if apps {
			flags = append(flags, "--applications")
		}
		p := exec.CommandContext(cmd.Context(), "project-gitops", append(flags, "--", args[0])...)
		p.Stdout = cmd.OutOrStdout()
		p.Stderr = cmd.ErrOrStderr()
		return p.Run()
	}}
	validate.Flags().BoolVar(&apps, "applications", false, "Allow internal image Applications")
	root.AddCommand(validate)
	return root
}

func operateGitOps(ctx context.Context, a appAPI, ns, name, op, preview string, w io.Writer) error {
	o, err := a.Get(ctx, projectSyncs, ns, name)
	if err != nil {
		return err
	}
	if op == "status" {
		return json.NewEncoder(w).Encode(o)
	}
	if o.Metadata.UID == "" || o.Metadata.DeletionTimestamp != "" || o.Metadata.Generation < 1 {
		return errors.New("sync unavailable")
	}
	ops := []map[string]any{{"op": "test", "path": "/metadata/uid", "value": o.Metadata.UID}, {"op": "test", "path": "/metadata/generation", "value": o.Metadata.Generation}}
	add := func(kind, path string, v any) {
		ops = append(ops, map[string]any{"op": kind, "path": path, "value": v})
	}
	paused := o.Spec["suspend"] == true
	switch op {
	case "preview", "reconcile":
		if paused != (op == "preview") {
			return errors.New("request a preview while paused or reconcile while active")
		}
		if len(o.Metadata.Annotations) == 0 {
			add("add", "/metadata/annotations", map[string]string{})
		}
		add("add", "/metadata/annotations/gitops.kube-dc.com~1requested-at", time.Now().UTC().Format(time.RFC3339Nano))
	case "approve", "resume":
		if !paused || !regexp.MustCompile("^sha256:[0-9a-f]{64}$").MatchString(preview) || preview != o.Status["preview"] || appNum(o.Status, "observedGeneration") != o.Metadata.Generation {
			return errors.New("review a fresh preview before activation")
		}
		add("test", "/status/preview", preview)
		add("add", "/spec/approvedPreview", preview)
		add("replace", "/spec/suspend", false)
	case "pause":
		add("replace", "/spec/suspend", true)
	default:
		return errors.New("unknown action")
	}
	if err := a.PatchJSON(ctx, projectSyncs, ns, name, ops); err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, "Request recorded. Check gitops status for the result.")
	return err
}

func waitGitOps(ctx context.Context, a appAPI, ns, name, revision string, every time.Duration, w io.Writer) error {
	if revision != "" && !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(revision) {
		return errors.New("use a full commit SHA")
	}
	id := ""
	seen := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		o, err := a.Get(ctx, projectSyncs, ns, name)
		if err != nil {
			return err
		}
		if id != "" && id != o.Metadata.UID || o.Metadata.UID == "" || o.Metadata.DeletionTimestamp != "" {
			return errors.New("sync deleted or replaced")
		}
		id = o.Metadata.UID
		if o.Metadata.Generation > 0 && appNum(o.Status, "observedGeneration") == o.Metadata.Generation {
			checked := appStr(o.Status, "checkedRevision")
			if revision != "" && checked == revision {
				seen = true
			}
			if seen && checked != revision {
				return errors.New("requested revision superseded")
			}
			if o.Status["phase"] == "Blocked" || o.Spec["suspend"] == true {
				return fmt.Errorf("sync stopped (%s)", appStr(o.Status, "reason"))
			}
			healthy := appStr(o.Status, "healthyRevision")
			if o.Status["phase"] == "Ready" && healthy != "" && healthy == appStr(o.Status, "appliedRevision") && (revision == "" || healthy == revision || checked == revision) {
				_, err = fmt.Fprintf(w, "Healthy %s (checked %s)\n", healthy, checked)
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(every):
		}
	}
}
