package clusterinit

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// An installation without VMs (`--no-kubevirt`) is scaffolded without
// KubeVirt and without managed SSH (kube-dc docs/prd/vm-ssh-on-by-default.md,
// D7): add-cluster.sh selects platform/components/no-kubevirt and leaves the
// Keycloak journal component (platform/keycloak/components/vmssh-journal) out.
const (
	// ScaffoldNoKubeVirtEnv tells add-cluster.sh the cluster runs no VMs.
	ScaffoldNoKubeVirtEnv = "SCAFFOLD_NO_KUBEVIRT"
	// noKubeVirtCapability marks an add-cluster.sh that reads it.
	noKubeVirtCapability = "# scaffold-capability: no-kubevirt-v1"
	// vmSSHJournalComponent is what a starter without the capability may
	// still select for every new installation.
	vmSSHJournalComponent = "keycloak/components/vmssh-journal"
)

// noKubeVirtScaffold hands --no-kubevirt to add-cluster.sh. A starter that
// cannot read it but selects the managed SSH journal is refused before any
// file is written: it would give an installation without VMs the journal and
// its identity Job. A starter that has neither (it predates the journal) is
// scaffolded as before, with a note that it keeps the KubeVirt render.
func noKubeVirtScaffold(fleetRepo string, env map[string]string, out io.Writer) error {
	body, err := os.ReadFile(filepath.Join(fleetRepo, "bootstrap", "add-cluster.sh"))
	if err != nil {
		return fmt.Errorf("scaffold: --no-kubevirt: read add-cluster.sh: %w", err)
	}
	script := string(body)
	switch {
	case strings.Contains(script, noKubeVirtCapability):
		env[ScaffoldNoKubeVirtEnv] = "true"
	case strings.Contains(script, vmSSHJournalComponent):
		return fmt.Errorf("scaffold: --no-kubevirt needs a fleet or starter revision with no-kubevirt-v1 support: this add-cluster.sh selects the managed SSH journal for every new installation")
	default:
		fmt.Fprintln(out, "[scaffold] --no-kubevirt: this starter does not select platform/components/no-kubevirt; the cluster keeps the KubeVirt render (add the component to clusters/<name>/platform.yaml to remove it)")
	}
	return nil
}
