package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRegistryLoginDocker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	const host = "images.example.com"
	const fixture = "fixture.synthetic.example"
	for _, ok := range []bool{false, true} {
		dir := t.TempDir()
		exe := filepath.Join(dir, "docker")
		script := `#!/bin/sh
set -eu
[ "$#" = 5 ] && [ "$1" = login ] && [ "$2" = images.example.com ] && [ "$3" = --username ] && [ "$4" = kube-dc ] && [ "$5" = --password-stdin ] || exit 42
IFS= read -r line
test "$line" = fixture.synthetic.example
echo "$line"
echo "$line" >&2
`
		if !ok {
			script += "exit 1\n"
		}
		if err := os.WriteFile(exe, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := loginDocker(t.Context(), exe, host, strings.NewReader(fixture+"\n"), &out)
		if (err == nil) != ok || strings.Contains(out.String(), fixture) || (err != nil && strings.Contains(err.Error(), fixture)) || strings.Contains(out.String(), host) != ok {
			t.Fatal("unexpected login outcome or diagnostic")
		}
	}
}
func TestRegistryLoginRejectsInvalidTargets(t *testing.T) {
	for _, args := range [][]string{{"login"}, {"login", "../other"}, {"login", "images", "--namespace", "a/b"}, {"login", "images", "--expect-host", "https://images.example.org"}, {"login", "images", "--expect-host="}, {"login", "images", "--namespace="}} {
		cmd := registryCmd()
		cmd.SetArgs(args)
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		if err := cmd.Execute(); err == nil || (len(args) > 1 && !strings.Contains(err.Error(), "invalid registry")) {
			t.Error("expected argument refusal")
		}
	}
}

func TestRegistryProject(t *testing.T) {
	if !registryProject("org-dev", "org-dev-qa") || registryProject("org-dev", "other-qa") || registryProject("org-dev", "org-dev-") || registryProject("org-dev", "org-dev-a/b") {
		t.Fatal("wrong registry namespace selection")
	}
}
