//go:build windows

package kubeconfig

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
)

// A save that gives up because another program keeps the kubeconfig open says
// so, and the kubeconfig is left as it was (V12 W2).
func TestSaveThatGivesUpOnAnOpenKubeconfigSaysSo(t *testing.T) {
	m, path := newTestManager(t)
	writeConfig(t, path, othersConfig())
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path) // as kubectl opens it
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	err = m.AddKubeDCContexts(projectParams("dev"))
	if !errors.Is(err, atomicfile.ErrInUse) {
		t.Fatalf("err %v, want atomicfile.ErrInUse", err)
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "failed to write kubeconfig: "+path+" is in use by another program") ||
		!strings.Contains(msg, "the file was left as it was") {
		t.Errorf("message %q", msg)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the kubeconfig changed")
	}
}
