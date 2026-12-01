package initform

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/setup"
)

func (m *PanelModel) storageLayouts() []setup.StorageLayout {
	requests, err := m.resourceRequests()
	if err != nil {
		return nil
	}
	var hosts []setup.HostResources
	for _, req := range requests {
		snapshot, ok := m.workflow.hostSnapshots[req.Host.ID]
		if !ok || snapshot.Err != nil || resourceIdentity(req) != resourceIdentity(snapshot.Request) {
			continue
		}
		hosts = append(hosts, snapshot.Resources)
	}
	layouts := setup.SuggestStorageLayouts(hosts, m.request().Host.ID, time.Now().UTC(), m.st.storageDevices())
	// A disk-mapping suggestion must reflect an explicit durability choice.
	if replicas, err := strconv.Atoi(m.st.CephReplicationSize); err == nil && replicas >= 1 && replicas <= 3 {
		for i := range layouts {
			layout := &layouts[i]
			if layout.Mode != clusterinit.RookCephMultiNode || string(layout.Mode) != m.st.OSMode || replicas > len(layout.Assignments) {
				continue
			}
			minimum := layout.Assignments[0].SizeBytes
			for _, a := range layout.Assignments {
				minimum = min(minimum, a.SizeBytes)
			}
			layout.Replicas = replicas
			layout.CapacityBytes = minimum / 5 * 4 / uint64(replicas) * uint64(len(layout.Assignments))
		}
	}
	return layouts
}

func (m *PanelModel) selectStorageMode(id string) {
	changed, err := m.st.spec().SelectStorageMode(id)
	if err != nil {
		m.notice = err.Error()
		return
	}
	if !changed {
		return
	}
	m.changed()
	m.notice = "Storage layout selected. Configure only this layout."
}

func (m *PanelModel) storageFields() []panelField {
	requests, _ := m.resourceRequests()
	var nodes []string
	for _, req := range requests {
		nodes = append(nodes, req.Host.ID)
	}
	guided := formspec.GuidedStorageFields(m.st.spec(), nodes)
	fields := radioRows(guided.Layout, "storage-mode:")
	fields = append(fields, panelField{Section: "Storage", Label: "Inspect storage hosts", Action: "discover-hosts", Kind: panelAction, Desc: "Read disk facts over verified SSH. No disk changes."})
	if len(nodes) > 1 {
		fields = append(fields, panelField{Section: "Storage", Label: "Inspect server", Kind: panelSelect, Options: nodes,
			Get: func(*State) string { return m.request().Host.ID }, Set: func(_ *State, node string) { m.selectInspectedHost(node) }, Desc: "Choose the server shown in the disk list."})
	}
	if m.st.Mode == string(clusterinit.ModeInstall) {
		for _, layout := range m.storageLayouts() {
			if layout.ID != m.st.storageChoice() || len(layout.Assignments) == 0 {
				continue
			}
			fields = append(fields, panelField{Section: "Storage", Label: "Use suggested mapping", Kind: panelAction, Action: "storage-layout:" + layout.ID, Desc: storageLayoutDescription(layout)})
		}
	}
	for _, f := range guided.Disks {
		fields = append(fields, fromSpec(f, func(err error) { m.notice = err.Error() }))
	}
	if m.st.OSMode == string(clusterinit.RookCephPVC) {
		fields = append(fields, panelField{Section: "Storage", Label: "Inspect provider class", Kind: panelAction, Action: "provider-storage", Desc: "Read class settings on the selected target. Does not create test volumes."})
	}
	label := "Show disk details"
	if m.workflow.storageDetails {
		label = "Hide disk details"
	}
	fields = append(fields, panelField{Section: "Storage", Label: label, Action: "storage-details", Kind: panelAction, Desc: "Show disk identities, usage checks, and discovery errors."})
	return fields
}

func storageLayoutDescription(layout setup.StorageLayout) string {
	var parts []string
	for _, a := range layout.Assignments {
		parts = append(parts, a.Node+" → "+a.Device)
	}
	return strings.Join(parts, ", ") + fmt.Sprintf(" · about %.0f GiB · %d data copies", float64(layout.CapacityBytes)/(1<<30), layout.Replicas)
}

func (m *PanelModel) selectStorageLayout(id string) {
	if m.st.Mode != string(clusterinit.ModeInstall) {
		m.notice = "Storage proposals apply to a fresh install. Review existing storage before adopt or resume."
		return
	}
	for _, layout := range m.storageLayouts() {
		if layout.ID != id {
			continue
		}
		var assignments []formspec.NodeDevice
		for _, a := range layout.Assignments {
			assignments = append(assignments, formspec.NodeDevice{Node: a.Node, Device: a.Device})
		}
		m.st.spec().UseStorageLayout(layout.Mode, assignments, layout.BackingSizeGiB)
		m.changed()
		m.notice = "Mapping selected. Inspect again before installation."
		return
	}
	m.notice = "The proposal is no longer supported by fresh observations. Inspect storage hosts again."
}

func (m *PanelModel) storageSummary() []string {
	if m.st.OSMode == string(clusterinit.RookDisabled) {
		return []string{"Storage disabled: metrics, logs, and Grafana backups are unavailable."}
	}
	if m.st.storageChoice() == "raw" {
		count := len(m.st.storageDevices())
		if m.st.OSMode == string(clusterinit.RookCephLocal) && m.st.OSDNode != "" {
			count = 1
		}
		if count == 0 {
			return []string{"Inspect hosts, then select a disk mapping."}
		}
		disks := 0
		for _, devices := range m.st.storageDevices() {
			disks += len(strings.Split(devices, ","))
		}
		line := fmt.Sprintf("%d server(s) · %d disk(s) · %s data copies", count, disks, m.st.storageReplication())
		if m.st.storageReplication() == "1" {
			line += " · no redundancy"
		} else {
			line += " · host loss can interrupt storage"
		}
		return []string{line}
	}
	if m.st.storageChoice() == "file-one" {
		return []string{"Evaluation only · shared disk space · no redundancy"}
	}
	if m.workflow != nil && m.workflow.providerStorage.Name == m.st.StorageClass && !m.workflow.providerStorage.ObservedAt.IsZero() && time.Since(m.workflow.providerStorage.ObservedAt) < 5*time.Minute {
		return m.workflow.providerStorage.Summary()
	}
	return []string{"Provider storage: unverified. Inspect the class, then test block support and placement."}
}
