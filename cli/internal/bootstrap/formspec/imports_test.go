package formspec

import (
	"os/exec"
	"strings"
	"testing"
)

// The service layer is what a second front end uses, so it must not carry
// the terminal UI with it: no Bubble Tea, Lip Gloss or other Charm package,
// and no package of the TUI tree, directly or through any dependency. This
// is the rule that keeps the form logic where both front ends can reach it.
func TestServiceLayerImportsNoTerminalUI(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go command is not on PATH")
	}
	out, err := exec.Command(gobin, "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps: %v\n%s", err, out)
	}
	deps := strings.Fields(string(out))
	if len(deps) < 10 || !contains(deps, "github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit") {
		t.Fatalf("go list -deps returned an implausible list: %v", deps)
	}
	for _, dep := range deps {
		if forbiddenDependency(dep) {
			t.Errorf("formspec depends on %s; the service layer must not import a terminal UI package", dep)
		}
	}
}

func forbiddenDependency(pkg string) bool {
	return strings.HasPrefix(pkg, "charm.land/") ||
		strings.HasPrefix(pkg, "github.com/charmbracelet/") ||
		pkg == "github.com/shalb/kube-dc/cli/internal/bootstrap/tui" ||
		strings.HasPrefix(pkg, "github.com/shalb/kube-dc/cli/internal/bootstrap/tui/")
}

// The rule itself is checked, so a renamed module cannot make it pass by
// matching nothing.
func TestForbiddenDependencyRule(t *testing.T) {
	for _, pkg := range []string{"charm.land/bubbletea/v2", "charm.land/lipgloss/v2", "github.com/charmbracelet/x/ansi",
		"github.com/shalb/kube-dc/cli/internal/bootstrap/tui", "github.com/shalb/kube-dc/cli/internal/bootstrap/tui/screens/initform"} {
		if !forbiddenDependency(pkg) {
			t.Errorf("%s is not refused", pkg)
		}
	}
	for _, pkg := range []string{"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit", "strings", "github.com/shalb/kube-dc/cli/internal/bootstrap/tuning"} {
		if forbiddenDependency(pkg) {
			t.Errorf("%s is refused", pkg)
		}
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
