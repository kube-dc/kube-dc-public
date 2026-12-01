package initform

import (
	"fmt"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/setup"
)

func (m *PanelModel) selectNetworkPattern(pattern string) {
	changed, err := m.st.spec().SelectNetworkPattern(pattern)
	if err != nil {
		m.notice = err.Error()
		return
	}
	if !changed {
		return
	}
	m.changed()
	m.notice = "Tenant network selected. Confirm the address plan and switch configuration."
}

func (m *PanelModel) suggestedInterfaces() map[string]string {
	requests, err := m.resourceRequests()
	if err != nil {
		return nil
	}
	machines := map[string]int{}
	for _, req := range requests {
		machines[m.workflow.hostSnapshots[req.Host.ID].Resources.Host.Facts.MachineID]++
	}
	result := map[string]string{}
	for _, req := range requests {
		snapshot, exists := m.workflow.hostSnapshots[req.Host.ID]
		if !exists || snapshot.Err != nil || req.Host.HostKeySHA256 == "" || resourceIdentity(req) != resourceIdentity(snapshot.Request) || machines[snapshot.Resources.Host.Facts.MachineID] != 1 {
			continue
		}
		var choices []string
		for _, c := range setup.NetworkCandidates(snapshot.Resources, time.Now().UTC()) {
			if c.Suggested {
				choices = append(choices, c.Name)
			}
		}
		if len(choices) == 1 {
			result[req.Host.ID] = choices[0]
		}
	}
	return result
}

func (m *PanelModel) selectSuggestedInterfaces() {
	if m.st.Mode != string(clusterinit.ModeInstall) {
		m.notice = "Review the existing network before adopt or resume."
		return
	}
	choices := m.suggestedInterfaces()
	if len(choices) == 0 {
		m.notice = "No unambiguous interface suggestion. Inspect hosts and review network details."
		return
	}
	if err := m.st.spec().UseInterfaces(choices); err != nil {
		m.notice = err.Error()
		return
	}
	m.changed()
	m.notice = "Interface mapping selected. Confirm switch VLANs, then inspect again."
}

// radioRows shows a radio field as one row per option; activating a row
// sends action prefix+value.
func radioRows(f formspec.Field, prefix string) []panelField {
	var rows []panelField
	for _, option := range f.Options {
		value := option.Value
		rows = append(rows, panelField{Section: f.Section, Label: option.Label, Desc: option.Description, Kind: panelRadio, Action: prefix + value,
			Get: func(s *State) string { return boolStr(f.Get(s.spec()) == value) }})
	}
	return rows
}

func (m *PanelModel) networkFields() []panelField {
	requests, _ := m.resourceRequests()
	var nodes []string
	for _, req := range requests {
		nodes = append(nodes, req.Host.ID)
	}
	guided := formspec.GuidedNetworkFields(m.st.spec(), nodes)
	notice := func(err error) { m.notice = err.Error() }
	fields := radioRows(guided.Pattern, "network-pattern:")
	fields = append(fields, panelField{Section: "Network", Label: "Inspect network hosts", Kind: panelAction, Action: "discover-hosts", Desc: "Read interfaces, link ownership, and routes over verified SSH. No host changes."})
	if len(nodes) > 1 {
		fields = append(fields, panelField{Section: "Network", Label: "Inspect server", Kind: panelSelect, Options: nodes,
			Get: func(*State) string { return m.request().Host.ID }, Set: func(_ *State, node string) { m.selectInspectedHost(node) }, Desc: "Choose the cached host inventory shown in network details."})
	}
	if choices := m.suggestedInterfaces(); len(choices) > 0 && m.st.Mode == string(clusterinit.ModeInstall) {
		var mappings []string
		for _, node := range nodes {
			if nic := choices[node]; nic != "" {
				mappings = append(mappings, node+" → "+nic)
			}
		}
		fields = append(fields, panelField{Section: "Network", Label: "Use suggested interfaces", Kind: panelAction, Action: "network-suggest", Desc: strings.Join(mappings, ", ") + ". Confirm switch connectivity."})
	}
	for _, f := range guided.Main {
		if f.Advanced && !m.workflow.networkAdvanced {
			continue
		}
		fields = append(fields, fromSpec(f, notice))
	}
	advancedLabel := "More network settings"
	if m.workflow.networkAdvanced {
		advancedLabel = "Fewer network settings"
	}
	fields = append(fields, panelField{Section: "Network", Label: advancedLabel, Kind: panelAction, Action: "network-advanced", Desc: "MTU, reserved addresses, anchors, and private platform endpoints. All other keys remain in Configuration."})
	if m.workflow.networkAdvanced {
		for _, f := range guided.More {
			// The public anchors are listed while the preset has a public
			// network, as they always were.
			if f.IsVisible(m.st.spec()) {
				fields = append(fields, fromSpec(f, notice))
			}
		}
	}
	detailsLabel := "Show network details"
	if m.workflow.networkDetails {
		detailsLabel = "Hide network details"
	}
	fields = append(fields, panelField{Section: "Network", Label: detailsLabel, Kind: panelAction, Action: "network-details", Desc: "Show link ownership, addresses, routes, and individual interface choices."})
	if m.workflow.networkDetails && m.resourcesCurrent() {
		for _, c := range setup.NetworkCandidates(m.workflow.resources, time.Now().UTC()) {
			if c.Selectable {
				fields = append(fields, panelField{Section: "Network", Label: "Use " + c.Name + " on " + m.request().Host.ID, Kind: panelAction, Action: "nic:" + c.Name, Desc: c.Reason})
			}
		}
	}
	return fields
}

func (m *PanelModel) networkSummary() []string {
	if m.st.Preset == string(clusterinit.PresetCustom) {
		return []string{"Custom environment · review Fleet layers in Configuration and Review."}
	}
	choices := m.suggestedInterfaces()
	return []string{fmt.Sprintf("%d hosts with interface suggestions · confirm switch VLANs and gateway.", len(choices))}
}
