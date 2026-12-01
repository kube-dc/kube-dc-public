package initform

import (
	"image/color"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	bttui "github.com/shalb/kube-dc/cli/internal/bootstrap/tui"
)

// panelKeyMap drives the help bar (bubbles/help). The keys mirror what
// updateNav/updateEditing actually handle; this exists so the footer's
// short help + the '?' full-help overlay stay in sync with the bindings.
type panelKeyMap struct {
	Nav              key.Binding
	Pane             key.Binding
	Edit             key.Binding
	Cycle            key.Binding
	Save             key.Binding
	Help             key.Binding
	Back             key.Binding
	Quit             key.Binding
	PageUp, PageDown key.Binding
}

func (k panelKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Nav, k.Pane, k.Edit, k.Save, k.Help, k.Quit}
}

func (k panelKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Nav, k.Pane},
		{k.PageUp, k.PageDown},
		{k.Edit, k.Cycle, k.Save},
		{k.Back, k.Help, k.Quit},
	}
}

func defaultPanelKeys() panelKeyMap {
	return panelKeyMap{
		Nav:      key.NewBinding(key.WithKeys("up", "down", "k", "j"), key.WithHelp("↑↓", "move")),
		Pane:     key.NewBinding(key.WithKeys("tab", "shift+tab"), key.WithHelp("tab", "switch pane")),
		Edit:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("↵", "edit/apply")),
		Cycle:    key.NewBinding(key.WithKeys("left", "right"), key.WithHelp("←→", "cycle option")),
		Save:     key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "save draft")),
		Help:     key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Back:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		Quit:     key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "b", "ctrl+u"), key.WithHelp("b/ctrl+u", "scroll up")),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "f", "ctrl+d"), key.WithHelp("f/ctrl+d", "scroll down")),
	}
}

// --- small layout helpers (local to initform; the screens package has
// its own copies, but that's a different package) ---

func padRight(s string, n int) string {
	if w := lipgloss.Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}

func colorWarnFG() color.Color { return lipgloss.Color("#FF9830") }

// panel.go is the Proxmox/ESXi-style install panel — a two-pane
// (sections | settings) random-access settings screen over the SAME
// initform.State + Apply + validators the huh wizard used, styled to
// match the Fleet dashboard (bttui). It replaces the one-question-at-a-
// time huh form: you jump to any section, edit any field in place, and
// Apply when the required fields validate. Thin-generator contract holds
// — the output is the same InitOptions, still expressible as flags.
//
// Data-driven: the whole form is a []panelField list (label + kind +
// get/set/validate/visible closures over State). The setting rows come from
// the form service layer (formspec), which owns the field set and the pure
// logic (visibility, validation, apply→InitOptions) and is shared with the
// engine protocol; this package adds the action rows and everything about
// presentation. View/Update are generic over that list.

// defaultDraftPath is where the 'S' save-draft writes when the panel
// wasn't told otherwise (CWD-relative). "decide later" → reload with
// `kube-dc bootstrap init --config kube-dc-init.draft.env`.
const defaultDraftPath = formspec.DraftFileName

type panelKind int

const (
	panelText   panelKind = iota // free-text input
	panelSelect                  // one of Options (enter cycles)
	panelToggle                  // bool (enter flips)
	panelRadio                   // mutually exclusive choice
	panelAction                  // e.g. Apply (enter triggers)
)

// panelField is one editable setting (or an action row). A setting row
// carries the service layer's field it shows (spec); action rows and rows
// about the panel itself (save path, filters, the inspected server) have none.
type panelField struct {
	Action   string
	Section  string
	Label    string
	Desc     string
	Kind     panelKind
	Options  []string             // panelSelect: allowed values
	Required bool                 // panelText: must be non-empty
	Get      func(*State) string  // display/edit value
	Set      func(*State, string) // commit
	Validate func(string) error   // optional, panelText
	Visible  func(*State) bool    // nil = always visible
	spec     *formspec.Field
}

func (f panelField) visible(st *State) bool { return f.Visible == nil || f.Visible(st) }

// fromSpec is the row that shows one service-layer field. A select with
// labelled options shows and takes the labels. onErr (nil-safe) receives a
// value the State refused.
func fromSpec(f formspec.Field, onErr func(error)) panelField {
	kind := panelText
	switch f.Kind {
	case formspec.KindSelect:
		kind = panelSelect
	case formspec.KindToggle:
		kind = panelToggle
	case formspec.KindRadio:
		kind = panelRadio
	}
	spec := f
	row := panelField{Section: f.Section, Label: f.Label, Desc: f.Desc, Kind: kind, Required: f.Required, Validate: f.Validate, spec: &spec}
	labelled := f.Labelled()
	shown := func(v string) string {
		for _, o := range f.Options {
			if o.Value == v && o.Label != "" {
				return o.Label
			}
		}
		return v
	}
	for _, o := range f.Options {
		if labelled {
			row.Options = append(row.Options, o.Label)
		} else {
			row.Options = append(row.Options, o.Value)
		}
	}
	if f.Get != nil {
		row.Get = func(s *State) string {
			if labelled {
				return shown(f.Get(s.spec()))
			}
			return f.Get(s.spec())
		}
	}
	if f.Set != nil {
		row.Set = func(s *State, v string) {
			if labelled {
				value, found := "", false
				for _, o := range f.Options {
					if o.Label == v {
						value, found = o.Value, true
					}
				}
				if !found {
					return
				}
				v = value
			}
			if err := f.Set(s.spec(), v); err != nil && onErr != nil {
				onErr(err)
			}
		}
	}
	if f.Visible != nil {
		row.Visible = func(s *State) bool { return f.Visible(s.spec()) }
	}
	return row
}

// panelFields is the plain form: the service layer's fields, then the
// environment editor and the apply action. Order defines section order +
// within-section field order.
func panelFields(states ...*State) []panelField {
	var first *formspec.State
	if len(states) > 0 && states[0] != nil {
		first = states[0].spec()
	}
	var fields []panelField
	for _, f := range formspec.Fields(first) {
		fields = append(fields, fromSpec(f, nil))
	}
	return append(fields,
		// --- Complete environment input ---
		panelField{Section: "Configuration", Label: "Environment settings", Kind: panelAction},
		// --- Review ---
		panelField{Section: "Review", Label: "Apply this configuration", Desc: "validate + build the plan + install", Kind: panelAction},
	)
}

func boolStr(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// sectionsOf returns the ordered unique section names from the field set.
func sectionsOf(fields []panelField) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		if !seen[f.Section] {
			seen[f.Section] = true
			out = append(out, f.Section)
		}
	}
	return out
}

// PanelModel is the Bubble Tea model for the install settings panel.
type PanelModel struct {
	workflow     *panelWorkflow
	light        bool
	manualScroll bool
	configFilter string
	st           *State
	fields       []panelField
	hint         string // sibling object-storage hint (rendered in Review)

	secCursor   int
	fieldCursor int // index into the CURRENT section's visible fields
	focus       panelFocus

	editing bool
	input   textinput.Model
	// editError is the current text-field validation error. It is rendered
	// inline while editing so Enter never appears to do nothing.
	editError string

	// fieldsVP scrolls the fields pane so a section with many fields (e.g.
	// Network / Storage) stays fully reachable on any terminal height.
	fieldsVP viewport.Model
	// fieldCursorLine is the content line of the focused field, so View can
	// scroll fieldsVP to keep the cursor visible.
	fieldCursorLine int
	// help + keys render the footer help bar; showHelp toggles the '?'
	// full-help overlay.
	help     help.Model
	keys     panelKeyMap
	showHelp bool

	// draftPath is where 'S' writes the save-draft spec (decide later).
	draftPath string
	// notice is a transient footer message (e.g. "saved draft → …").
	notice string

	width, height int

	// Outcomes read by RunPanel after the program exits.
	applied   bool
	cancelled bool
}

type panelFocus int

const (
	focusSections panelFocus = iota
	focusFields
)

// NewPanelModel builds the panel over st. siblingHint (may be "") is
// shown in the Review section.
func NewPanelModel(st *State, siblingHint string) *PanelModel {
	ti := textinput.New()
	ti.Prompt = "› "
	ti.CharLimit = 512

	h := help.New()
	h.Styles.ShortKey = bttui.KeyLabel
	h.Styles.ShortDesc = bttui.Muted
	h.Styles.ShortSeparator = bttui.Muted
	h.Styles.FullKey = h.Styles.ShortKey
	h.Styles.FullDesc = h.Styles.ShortDesc

	return &PanelModel{
		st: st, fields: panelFields(st), hint: siblingHint, input: ti,
		fieldsVP: viewport.New(), help: h, keys: defaultPanelKeys(),
		draftPath: defaultDraftPath,
	}
}

// visibleSections returns the section names that currently have ≥1
// visible field (so e.g. "Adopt" only appears in adopt mode). Review is
// always shown (it holds the Apply action). Order follows the field set.
func (m *PanelModel) visibleSections() []string {
	var out []string
	for _, s := range sectionsOf(m.fields) {
		if s == "Review" || len(m.visibleInSection(s)) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// clampCursors keeps secCursor/fieldCursor in range after a visibility
// change (e.g. cycling Mode adds/removes the Adopt section).
func (m *PanelModel) clampCursors() {
	if n := len(m.visibleSections()); m.secCursor >= n {
		m.secCursor = maxInt0(n-1, 0)
	}
	if m.secCursor < 0 {
		m.secCursor = 0
	}
	m.clampFieldCursor()
}

func (m *PanelModel) Init() tea.Cmd { return tea.RequestBackgroundColor }

// visibleInSection returns the currently-visible fields of section i.
func (m *PanelModel) visibleInSection(section string) []panelField {
	if section == "Configuration" {
		return m.configurationFields()
	}
	var out []panelField
	for _, f := range m.fields {
		if f.Section == section && f.visible(m.st) {
			out = append(out, f)
		}
	}
	return out
}

func (m *PanelModel) currentSection() string {
	secs := m.visibleSections()
	if m.secCursor < 0 || m.secCursor >= len(secs) {
		return ""
	}
	return secs[m.secCursor]
}

func (m *PanelModel) currentFields() []panelField { return m.visibleInSection(m.currentSection()) }

func (m *PanelModel) clampFieldCursor() {
	n := len(m.currentFields())
	if m.fieldCursor >= n {
		m.fieldCursor = maxInt0(n-1, 0)
	}
	if m.fieldCursor < 0 {
		m.fieldCursor = 0
	}
}

func maxInt0(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// validationErrors returns one message per unsatisfied REQUIRED/invalid
// visible field — the Apply gate + footer summary — then the checks across
// fields, as the service layer finds them. Pure.
func (m *PanelModel) validationErrors() []string {
	var fields []formspec.Field
	for _, f := range m.fields {
		if f.spec != nil {
			fields = append(fields, *f.spec)
		}
	}
	return formspec.ValidationErrors(m.st.spec(), fields)
}

// Applied / Cancelled expose the outcome to RunPanel.
func (m *PanelModel) Applied() bool   { return m.applied }
func (m *PanelModel) Cancelled() bool { return m.cancelled }

// Editing reports whether a text field currently owns the keyboard.
// The root-router uses this for DYNAMIC modality: while editing, every
// key (incl. digits/brackets/'q') is typed input; in nav mode the root's
// tab-switch keys work normally (manual TTY finding 2026-07-20 — the
// static always-modal gate trapped operators on the tab).
func (m *PanelModel) Editing() bool { return m.editing }

// MarkEmbedded adjusts help text for the root-router embed, where 'q'
// in nav mode DISCARDS the form and returns to the Fleet tab instead
// of quitting a standalone program.
func (m *PanelModel) MarkEmbedded() {
	m.keys.Quit = key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "discard + back"))
}

// saveDraft writes the current answers as a reusable spec (the 'S' key —
// "save values, decide later"). Best-effort: a work-in-progress draft may
// be incomplete or have object-storage disabled without consent, so
// Apply's consent error is tolerated — the draft captures whatever is
// filled and reloads via `init --config <draftPath>`.
func (m *PanelModel) saveDraft() {
	if m.workflow != nil && m.workflow.services.Demo != nil {
		m.saveDemoDraft()
		return
	}
	if k := m.st.unresolvedCredentialRef(); k != "" {
		// A saved draft cannot carry the marker: saving now would drop the
		// input without a trace.
		m.notice = "save refused: enter the path for " + k + " (Certificates), or clear it, first"
		return
	}
	scratch, err := m.st.draftOptions()
	if err != nil {
		m.notice = "save failed: " + err.Error()
		return
	}
	if err := clusterinit.WriteSpec(scratch, m.draftPath); err != nil {
		m.notice = "save failed: " + err.Error()
		return
	}
	m.notice = "saved draft → " + m.draftPath + "  (reload: init --config " + m.draftPath + ")"
}
