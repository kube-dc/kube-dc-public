package formspec

import (
	"errors"
	"os"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// PlanProblems are init's own refusals of the draft: InitOptions.Validate,
// then clusterinit.BuildPlan, the checks `bootstrap init` runs before it
// plans and that the form's fields do not repeat (a multi-node layout
// without disks, a new fleet repository without its owner, and so on). The
// terminal installer meets them in init after Review. Each refusal is shown
// on the field whose flag or settings key it names first; one that names
// none is shown on basics.mode, the field that says what init does.
// PlanProblems reads no file. The default fleet path is under this host's
// home directory.
func (s *State) PlanProblems() []Problem { return s.PlanProblemsFrom(os.UserHomeDir) }

// PlanProblemsFrom is PlanProblems with the home directory the default fleet
// path is under.
func (s *State) PlanProblemsFrom(home Home) []Problem {
	o, err := s.initOptions(home)
	if err != nil {
		return nil // Problems reports it
	}
	err = o.Validate()
	if err == nil {
		_, err = clusterinit.BuildPlan(o, clusterinit.FleetState{})
	}
	if err == nil {
		return nil
	}
	var out []Problem
	for _, msg := range refusals(err) {
		id := refusalField(msg)
		section := "Basics"
		for _, f := range GuidedForm(s) {
			if f.ID == id {
				section = f.Section
			}
		}
		out = append(out, Problem{Section: section, Field: id, Message: msg, label: section + ": "})
	}
	return out
}

// refusals splits init's error into its messages.
func refusals(err error) []string {
	text := err.Error()
	text = strings.TrimPrefix(text, "BuildPlan: ")
	if errors.Is(err, clusterinit.ErrValidation) {
		text = strings.TrimPrefix(text, clusterinit.ErrValidation.Error()+": ")
		return strings.Split(text, "; ")
	}
	return []string{text}
}

// refusalTokens map the flags and settings keys init's messages name to the
// guided form's fields. Longer tokens come before the shorter ones they
// start with.
var refusalTokens = []struct{ token, field string }{
	{"--node-external-ip", "basics.node-ip"},
	{"--name", "basics.name"},
	{"--domain", "basics.domain"},
	{"--email", "basics.email"},
	{"--installation-kind", "basics.installation-kind"},
	{"--fleet-mode", "fleet.fleet-mode"},
	{"--github-owner", "fleet.owner"},
	{"--github-repo", "fleet.repo-name"},
	{"--repo", "fleet.repo"},
	{"--provider-host", "fleet.provider-host"},
	{"--provider", "fleet.provider"},
	{"--preset", "network.pattern"},
	{"--ingress-address-layer", "network.ingress-address-layer"},
	{"--ingress-node", "network.ingress-nodes"},
	{"METALLB_", "network.ingress-address-layer"},
	{"KUBE_OVN_MASTER_NODES", "network.kube-ovn-master-nodes"},
	{"KUBE_OVN_GW_NODES", "network.gw-nodes"},
	{"EXT_PUBLIC_", "network.pattern"},
	{"EXT_NET_", "network.pattern"},
	{"--rook-osd-node", "storage.osd-node"},
	{"--rook-osd-size-gb", "storage.osd-size-gb"},
	{"--rook-osd-device", "storage.osd-device"},
	{"--ceph-storage-class", "storage.storage-class"},
	{"CEPH_MON_NODES", "storage.ceph-mon-nodes"},
	{"CEPH_REPLICATION_SIZE", "storage.ceph-replication-size"},
	{"--object-storage-mode", "storage.layout"},
	{"--ceph-node", "storage.layout"},
	{"--vm-storage-mode", "storage.vm-storage-mode"},
	{"--managed-services", "storage.managed-services"},
	{"--services-", "storage.managed-services"},
	{"--tls-", "certificates.tls-mode"},
	{"--trusted-ca-bundle", "certificates.trusted-ca-bundle"},
	{"--dns01-", "certificates.tls-mode"},
	{"--gpu-", "accelerators.gpu-platform"},
	{"--hami-", "accelerators.gpu-platform"},
	{"--allow-unpinned-adopt", "adopt.allow-unpinned-adopt"},
}

// refusalField is the field a refusal names first.
func refusalField(msg string) string {
	best, at := "basics.mode", len(msg)+1
	for _, t := range refusalTokens {
		if i := strings.Index(msg, t.token); i >= 0 && i < at {
			best, at = t.field, i
		}
	}
	return best
}
