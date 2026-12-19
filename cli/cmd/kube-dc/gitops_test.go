package main

import (
	"context"
	"errors"
	"github.com/shalb/kube-dc/cli/internal/k8sapi"
	"io"
	"strings"
	"testing"
	"time"
)

func TestGitOpsCommands(t *testing.T) {
	o := appObj(t, `{"metadata":{"uid":"s","generation":2},"spec":{"suspend":true},"status":{"observedGeneration":2}}`)
	a := &fakeAppAPI{apps: map[string]*k8sapi.Object{"s": o}}
	p := "sha256:" + strings.Repeat("a", 64)
	o.Status["preview"] = p
	act := func(v string) error {
		return operateGitOps(context.Background(), a, "ns", "s", "approve", v, io.Discard)
	}
	if act("stale") == nil || act(p) != nil || len(a.patches) != 1 {
		t.Fatal("preview not guarded")
	}
	o.Spec["approvedPreview"] = p
	if operateGitOps(context.Background(), a, "ns", "s", "resume", "", io.Discard) == nil || operateGitOps(context.Background(), a, "ns", "s", "resume", p, io.Discard) != nil {
		t.Fatal("resume requires a fresh preview")
	}
	sha := strings.Repeat("a", 40)
	o.Spec["suspend"] = false
	o.Status["healthyRevision"] = sha
	o.Status["appliedRevision"] = sha
	o.Status["phase"] = "Ready"
	if err := waitGitOps(context.Background(), a, "ns", "s", sha, time.Second, io.Discard); err != nil {
		t.Fatal(err)
	}
	o.Status["phase"] = "Progressing"
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if err := waitGitOps(ctx, a, "ns", "s", sha, time.Minute, io.Discard); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
