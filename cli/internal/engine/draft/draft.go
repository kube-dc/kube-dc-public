// Package draft serves the install draft over the engine protocol: the
// spec.describe, spec.get, spec.set, spec.import, spec.export, hosts.list,
// hosts.set and hosts.trust requests. It is
// a thin client of the form service layer (internal/bootstrap/formspec), the
// same one the terminal installer uses, so the two front ends show and
// produce the same form.
//
// The draft served is the guided form, the one the terminal installer shows
// when it can discover hosts. Its host data (the primary's node name, SSH
// target, pin and management address, the other hosts' SSH targets and
// pins, per-host interfaces and disks) is served as hosts.list and
// hosts.set, not as fields, so that a pin can only be kept or dropped by the
// host rules and never typed in through spec.set. A pin is added only by
// trusting a host: hosts.trust, or a person's answer to prompt.hostKey. A
// settings file read with spec.import adds none: see SpecImport. And no edit
// takes one away for good: a host the draft declares at the SSH target a pin
// was confirmed for gets that pin back (Session.pins).
//
// Every other request is answered with unsupported, naming the work package
// that brings it.
package draft

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
	"github.com/shalb/kube-dc/cli/internal/engine/server"
)

// MaxValueLength is the longest value spec.set takes for one field, in
// characters: the terminal installer's limit for the same fields.
const MaxValueLength = 512

// Backend opens a draft session per connection.
type Backend struct {
	// Initial, when set, gives each new session its starting draft. By
	// default a session starts from the form's defaults over init's flag
	// defaults (clusterinit.InitDefaults) and the default fleet path, as
	// `kube-dc bootstrap init` opens its form with no settings file.
	Initial func() *formspec.State
	// Getenv, when set, reads the environment values the draft's material
	// may come from (the DNS-01 solver credentials). By default it is
	// os.Getenv: the engine host's environment, as init reads it.
	Getenv clusterinit.Getenv
	// Home, when set, is the home directory the default fleet path is
	// under. By default it is os.UserHomeDir: the engine host's, as init
	// uses it.
	Home formspec.Home
}

// Open starts a new draft with a random session ID.
func (b Backend) Open(_ context.Context, front server.Frontend, _ protocol.ClientInfo) (server.Session, error) {
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, fmt.Errorf("cannot name the session: %w", err)
	}
	// As init opens its form: its flag defaults, and the default fleet path
	// it fills in before the form (DefaultFleetRepo).
	host := Host{Getenv: b.Getenv, Home: b.Home}.withDefaults()
	o := clusterinit.InitDefaults()
	clusterinit.DefaultFleetRepo(o, host.Home)
	st := formspec.InitialState(o)
	if b.Initial != nil {
		st = b.Initial()
	}
	return NewSessionOn("s-"+hex.EncodeToString(id[:]), st, host).UseFrontend(front), nil
}

// Host is what a draft reads from the host the engine runs on, besides the
// files the draft names: the environment the DNS-01 credentials may come
// from, and the home directory the default fleet path is under. A nil
// member means the engine host's own, as init reads it.
type Host struct {
	Getenv clusterinit.Getenv
	Home   formspec.Home
}

func (h Host) withDefaults() Host {
	if h.Getenv == nil {
		h.Getenv = os.Getenv
	}
	if h.Home == nil {
		h.Home = os.UserHomeDir
	}
	return h
}

// Session is one draft. Its methods may be called concurrently.
type Session struct {
	server.UnsupportedSession

	mu       sync.Mutex
	st       *formspec.State
	revision int64
	host     Host
	// file is the settings file spec.import read the draft from, which
	// spec.export writes the draft over; nil before an import.
	file *formspec.SettingsFile
	// front is the connection, for its redactor; nil in a test that has
	// none.
	front server.Frontend
	// pins are the pins the draft has held during the session, by the
	// endpoint each was confirmed for (endpoint: the SSH target without its
	// login name), because the key belongs to the SSH server there. A pin
	// goes from the draft when hosts.set changes its host's target or
	// leaves the host out, or spec.import reads a file without it; when the
	// draft declares any host at that endpoint again, under the same name or
	// another, in the same role or another, with the same login or another,
	// the pin is back (restorePins). So no edit of the draft turns a pinned
	// endpoint into one prompt.hostKey offers as new, whoever makes it. The
	// first pin of an endpoint is the one kept; another key for it is a
	// mismatch. No 1.0 method replaces a pin within a session (a later
	// minor may add a person's request that does): a host re-installed at
	// the same endpoint is trusted again in a new session, where an
	// imported pin is listed and not applied.
	pins map[string]string
}

// endpoint is what a pin is bound to: the SSH target without its login name
// ("admin@192.0.2.10" and "root@192.0.2.10" reach the same server), in lower
// case, an IP address in its canonical form (an IPv6 address compressed or
// not, with or without brackets, is one endpoint) and a port as a number. A
// port is kept even when it is 22: an SSH configuration may give a name
// another port, so "lab" and "lab:22" may be two servers (Sol round 9). A
// target that is an SSH config alias is its own endpoint.
func endpoint(sshTarget string) string {
	if i := strings.LastIndex(sshTarget, "@"); i >= 0 {
		sshTarget = sshTarget[i+1:]
	}
	host, port := sshTarget, ""
	if h, p, err := net.SplitHostPort(host); err == nil {
		host, port = h, p
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	// An IPv6 zone (fe80::1%eth0) names an interface, whose case counts;
	// the rest of a name or address does not.
	zone := ""
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host, zone = host[:i], host[i:]
	}
	host = strings.ToLower(host)
	// A name is kept as it is written, its root dot included: an SSH
	// configuration may make node.example.test and node.example.test. two
	// aliases for two servers (Sol round 6).
	if ip, err := netip.ParseAddr(host + zone); err == nil {
		host, zone = ip.Unmap().String(), ""
	}
	host += zone
	if n, err := strconv.Atoi(port); err == nil && n >= 0 {
		port = strconv.Itoa(n)
	}
	if port == "" {
		return host
	}
	return net.JoinHostPort(host, port)
}

// UseFrontend gives the session the connection it serves, so that it can
// register secrets it meets outside a prompt with the connection's redactor.
// Call it before the session serves a request.
func (s *Session) UseFrontend(front server.Frontend) *Session {
	s.front = front
	return s
}

// NewSession serves st, which the session owns from now on, at revision 1,
// on the engine host's own environment and home directory.
func NewSession(id string, st *formspec.State) *Session { return NewSessionOn(id, st, Host{}) }

// NewSessionOn is NewSession with what the draft reads from the host.
func NewSessionOn(id string, st *formspec.State, host Host) *Session {
	s := &Session{UnsupportedSession: server.UnsupportedSession{SessionID: id}, st: st, revision: 1, host: host.withDefaults(),
		pins: map[string]string{}}
	s.recordPins(st)
	// A starting draft that pins one endpoint with two keys keeps the
	// first; every host at a pinned endpoint has its pin from the start.
	st.UnpinHostKeys(func(h formspec.Host) bool {
		return h.SSHTarget == "" || s.pins[endpoint(h.SSHTarget)] == h.HostKeySHA256
	})
	s.restorePins(st)
	return s
}

// Draft returns a copy of the draft and its revision, for a front end in the
// same process.
func (s *Session) Draft() (*formspec.State, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Clone(), s.revision
}

// fields are the fields the draft serves, in display order.
func fields(st *formspec.State) []formspec.Field {
	var out []formspec.Field
	for _, f := range formspec.GuidedForm(st) {
		if served(f) {
			out = append(out, f)
		}
	}
	return out
}

// served reports whether a field of the guided form is a spec field. Host
// data is served by hosts.list and hosts.set instead.
func served(f formspec.Field) bool {
	return f.Section != "Hosts" && f.ID != "basics.ssh-host" && f.Host == ""
}

// SpecDescribe returns the form's sections and fields.
func (s *Session) SpecDescribe(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
	s.mu.Lock()
	fs := fields(s.st)
	s.mu.Unlock()
	var sections []protocol.FormSection
	for _, f := range fs {
		if len(sections) == 0 || sections[len(sections)-1].Title != f.Section {
			sections = append(sections, protocol.FormSection{ID: formspec.SectionID(f.Section), Title: f.Section, Fields: []protocol.FormField{}})
		}
		sec := &sections[len(sections)-1]
		sec.Fields = append(sec.Fields, describe(f))
	}
	return protocol.SpecDescribeResult{Sections: sections}, nil
}

func describe(f formspec.Field) protocol.FormField {
	kind := protocol.FieldText
	switch f.Kind {
	case formspec.KindSelect:
		kind = protocol.FieldSelect
	case formspec.KindRadio:
		kind = protocol.FieldRadio
	case formspec.KindToggle:
		kind = protocol.FieldToggle
	}
	out := protocol.FormField{ID: f.ID, Label: f.Label, Description: f.Desc, Kind: kind, Required: f.Required, Advanced: f.Advanced, ConfigKey: f.ConfigKey}
	for _, o := range f.Options {
		out.Options = append(out.Options, protocol.FieldOption{Value: o.Value, Label: o.Label, Description: o.Description})
	}
	return out
}

// SpecGet returns the draft.
func (s *Session) SpecGet(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
	return render(s.snapshot())
}

// snapshot is the draft at one revision, for render, which reads files and
// therefore runs outside the session's lock: a slow or stuck file read
// holds up its own request only.
type snapshot struct {
	revision int64
	st       *formspec.State
	host     Host
}

func (s *Session) snapshot() snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

func (s *Session) snapshotLocked() snapshot {
	return snapshot{revision: s.revision, st: s.st.Clone(), host: s.host}
}

// SpecSet applies changes in order, all or none.
func (s *Session) SpecSet(_ context.Context, p protocol.SpecSetParams) (protocol.SpecState, error) {
	sn, err := s.specSet(p)
	if err != nil {
		return protocol.SpecState{}, err
	}
	return render(sn)
}

func (s *Session) specSet(p protocol.SpecSetParams) (snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.current(p.Revision); err != nil {
		return snapshot{}, err
	}
	next := s.st.Clone()
	byID := map[string]formspec.Field{}
	for _, f := range fields(next) {
		byID[f.ID] = f
	}
	for i, ch := range p.Changes {
		at := fmt.Sprintf("params.changes[%d]", i)
		f, ok := byID[ch.ID]
		if !ok {
			return snapshot{}, invalid(ch.ID, "unknown-field", "%s.id: the form has no field %q", at, ch.ID)
		}
		value, reason, err := accept(f, ch.Value)
		if err != nil {
			return snapshot{}, invalid(f.ID, reason, "%s.value: %v", at, err)
		}
		if err := f.Set(next, value); err != nil {
			reason := "refused"
			if errors.Is(err, formspec.ErrNetworkNeedsMigration) || errors.Is(err, formspec.ErrStorageNeedsMigration) {
				reason = "needs-migration"
			}
			return snapshot{}, invalid(f.ID, reason, "%s: %v", at, err)
		}
	}
	s.commit(next)
	return s.snapshotLocked(), nil
}

// accept checks a value against its field and returns it as the form stores
// it: a toggle's true or false as yes or no, text trimmed, as the terminal
// installer trims what is typed.
// A refusal names its reason: "too-long" or "unknown-option". A text value
// with a control character is not refused here: it is stored, and the form's
// own rule gives the field its error, as the terminal installer shows it for
// the same value.
func accept(f formspec.Field, value string) (string, string, error) {
	if utf8.RuneCountInString(value) > MaxValueLength {
		return "", "too-long", fmt.Errorf("longer than %d characters", MaxValueLength)
	}
	switch f.Kind {
	case formspec.KindToggle:
		switch value {
		case "true":
			return "yes", "", nil
		case "false":
			return "no", "", nil
		}
		return "", "unknown-option", errors.New("the value is not true or false")
	case formspec.KindSelect, formspec.KindRadio:
		for _, o := range f.Options {
			if o.Value == value {
				return value, "", nil
			}
		}
		return "", "unknown-option", fmt.Errorf("the value is not one of the options of %s", f.ID)
	}
	return strings.TrimSpace(value), "", nil
}

// HostsList returns the declared hosts.
func (s *Session) HostsList(context.Context, protocol.HostsListParams) (protocol.HostsListResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hosts(), nil
}

// HostsSet replaces the declared hosts, all or none.
func (s *Session) HostsSet(_ context.Context, p protocol.HostsSetParams) (protocol.HostsListResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.current(p.Revision); err != nil {
		return protocol.HostsListResult{}, err
	}
	declared := map[string]formspec.Host{}
	for _, h := range s.st.DeclaredHosts() {
		declared[h.ID] = h
	}
	hosts := make([]formspec.Host, len(p.Hosts))
	for i, h := range p.Hosts {
		if want := protocol.HostRole(formspec.Host{Primary: h.Primary}.Role()); h.Role != want {
			return protocol.HostsListResult{}, invalid(fmt.Sprintf("hosts[%d].role", i), "role",
				"params.hosts[%d].role: the form has one server, the primary; every other host is an agent", i)
		}
		hosts[i] = formspec.Host{ID: h.ID, SSHTarget: h.SSHTarget, Primary: h.Primary, ManagementAddress: h.ManagementAddress,
			NIC: h.NIC, Disk: h.Disk, Ingress: h.Ingress, HostKeySHA256: h.HostKeySHA256}
		// Naming the pin the session holds for this host at this target is
		// naming the pin it gets back, when the form keeps none for it;
		// restorePins puts it there.
		if prev, ok := declared[h.ID]; (!ok || prev.SSHTarget != h.SSHTarget || prev.HostKeySHA256 == "") &&
			h.HostKeySHA256 != "" && h.HostKeySHA256 == s.pins[endpoint(hosts[i].SSHTarget)] {
			hosts[i].HostKeySHA256 = ""
		}
	}
	next := s.st.Clone()
	if err := next.SetDeclaredHosts(hosts); err != nil {
		var he *formspec.HostError
		if errors.As(err, &he) {
			field := "hosts"
			if he.Index >= 0 {
				field = fmt.Sprintf("hosts[%d].%s", he.Index, he.Field)
			}
			return protocol.HostsListResult{}, invalid(field, "invalid-host", "params.%s", he.Error())
		}
		return protocol.HostsListResult{}, invalid("hosts", "invalid-host", "params.hosts: %v", err)
	}
	s.commit(next)
	return s.hosts(), nil
}

// HostsTrust pins a host key a person confirmed for the host's current SSH
// target, at the revision the person was looking at. The server lets only a
// front end that asks a person call it.
func (s *Session) HostsTrust(_ context.Context, p protocol.HostsTrustParams) (protocol.HostsListResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.current(p.Revision); err != nil {
		return protocol.HostsListResult{}, err
	}
	if err := s.pinLocked(p.HostID, p.SSHTarget, p.FingerprintSHA256); err != nil {
		return protocol.HostsListResult{}, err
	}
	return s.hosts(), nil
}

// Pin pins the key a person trusted in answer to prompt.hostKey, for a front
// end in the same process: the demo engine's discovery. The pin is bound to
// the SSH target the key was shown for, not to a revision, because the
// person confirmed that host's key and not a draft; it is refused with
// CodeStale when the host's target has changed since. It returns the
// revision the draft is at afterwards.
func (s *Session) Pin(hostID, sshTarget, fingerprint string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.pinLocked(hostID, sshTarget, fingerprint); err != nil {
		return 0, err
	}
	return s.revision, nil
}

func (s *Session) pinLocked(hostID, sshTarget, fingerprint string) error {
	// On the wire the member is a fingerprint and nothing else; a front end
	// that took a public-key line from a console turns it into one.
	if fingerprint == "" || clusterinit.ValidateSSHHostKeyField(fingerprint) != nil {
		return invalid("fingerprintSHA256", "invalid-fingerprint", "params.fingerprintSHA256: must be a SHA256: fingerprint in OpenSSH form")
	}
	next := s.st.Clone()
	err := next.PinHostKey(hostID, sshTarget, fingerprint)
	if pin := s.pins[endpoint(sshTarget)]; err == nil && pin != "" && pin != fingerprint {
		// Another host at the same endpoint holds another pin: the key
		// belongs to the endpoint, and its first pin is the one kept.
		err = formspec.ErrHostKeyPinned
	}
	switch {
	case err == nil:
		s.commit(next)
		return nil
	case errors.Is(err, formspec.ErrHostNotDeclared):
		// The ID came from the front end and is not repeated: a cut or
		// quoted copy is beyond what the redactor can find.
		return &protocol.Error{Code: protocol.CodeNotFound, Message: "the draft declares no such host",
			Data: &protocol.ErrorData{Reason: "unknown-host", Field: "hostId"}}
	case errors.Is(err, formspec.ErrHostTargetChanged):
		return &protocol.Error{Code: protocol.CodeStale,
			Message: "the host no longer has the SSH target the key was confirmed for",
			Data: &protocol.ErrorData{Reason: "stale-ssh-target", Field: "sshTarget",
				NextAction: "Read the hosts again, inspect the host at its current target and confirm its key."}}
	case errors.Is(err, formspec.ErrHostKeyPinned):
		return &protocol.Error{Code: protocol.CodeHostKeyMismatch,
			Message: "the host already has another pinned host key; a pin is never replaced",
			Data: &protocol.ErrorData{Reason: "host-key-mismatch", Field: "fingerprintSHA256",
				NextAction: "Check the host's key from a trusted console. If the host was re-installed, export the draft, import it on a new connection, where its old pin is listed and not applied, and trust the new key there."}}
	}
	return invalid("fingerprintSHA256", "invalid-fingerprint", "params.fingerprintSHA256: %v", err)
}

func (s *Session) hosts() protocol.HostsListResult {
	out := protocol.HostsListResult{Revision: s.revision, Hosts: []protocol.Host{}}
	for _, h := range s.st.DeclaredHosts() {
		out.Hosts = append(out.Hosts, protocol.Host{ID: h.ID, SSHTarget: h.SSHTarget, Role: protocol.HostRole(h.Role()), Primary: h.Primary,
			ManagementAddress: h.ManagementAddress, NIC: h.NIC, Disk: h.Disk, Ingress: h.Ingress, HostKeySHA256: h.HostKeySHA256})
	}
	return out
}

// current refuses a revision that is not the draft's.
func (s *Session) current(revision int64) error {
	if revision == s.revision {
		return nil
	}
	return &protocol.Error{Code: protocol.CodeStale,
		Message: fmt.Sprintf("the draft is at revision %d, not %d", s.revision, revision),
		Data:    &protocol.ErrorData{Reason: "stale-revision", NextAction: "Read the draft again and repeat the change."}}
}

// commit makes next the draft: its pins are remembered, and every host it
// declares at an endpoint the session holds a pin for has that pin, in the
// same step, so that two hosts at one endpoint are pinned together. The
// revision goes up when anything changed.
func (s *Session) commit(next *formspec.State) {
	s.recordPins(next)
	s.restorePins(next)
	before, _ := json.Marshal(s.st)
	after, _ := json.Marshal(next)
	if string(before) != string(after) {
		s.revision++
	}
	s.st = next
}

// restorePins gives each host of st without a pin the pin the session holds
// for its endpoint, if any.
func (s *Session) restorePins(st *formspec.State) {
	for _, h := range st.DeclaredHosts() {
		if pin := s.pins[endpoint(h.SSHTarget)]; pin != "" && h.HostKeySHA256 == "" && h.SSHTarget != "" {
			// The pin was valid when the draft held it, for this endpoint,
			// and the host has no pin, which PinHostKey checks again.
			_ = st.PinHostKey(h.ID, h.SSHTarget, pin)
		}
	}
}

// recordPins remembers the pins st holds for endpoints the session holds
// none for: the first pin of an endpoint is the one kept.
func (s *Session) recordPins(st *formspec.State) {
	for _, h := range st.DeclaredHosts() {
		if e := endpoint(h.SSHTarget); h.HostKeySHA256 != "" && h.SSHTarget != "" && s.pins[e] == "" {
			s.pins[e] = h.HostKeySHA256
		}
	}
}

// state is the draft as the protocol shows it.
// render is the draft as the protocol shows it. It reads the files the
// draft names, on the engine host, and holds no lock.
func render(sn snapshot) (protocol.SpecState, error) {
	st := sn.st
	fs := fields(st)
	errs := map[string][]string{}
	// Validation covers the whole guided form, host data included, so that
	// valid means what the terminal installer's Review means.
	problems := formspec.Problems(st, checkedFields(st))
	// The files and environment values the draft names are read here, on
	// the engine host, as init reads them before it plans.
	if p := st.MaterialProblem(sn.host.Getenv); p != nil {
		problems = append(problems, *p)
	}
	// What the form accepts, init may still refuse before it plans.
	if len(problems) == 0 {
		problems = st.PlanProblemsFrom(sn.host.Home)
	}
	for _, p := range problems {
		id := place(fs, st, p)
		errs[id] = append(errs[id], p.Message)
	}
	out := protocol.SpecState{Revision: sn.revision, Fields: []protocol.FieldState{}, Valid: len(problems) == 0}
	for _, f := range fs {
		v := f.Get(st)
		if f.Kind == formspec.KindToggle {
			v = fmt.Sprint(v == "yes")
		}
		fsState := protocol.FieldState{ID: f.ID, Value: v, Visible: f.IsVisible(st)}
		if fsState.Visible {
			fsState.Error = strings.Join(errs[f.ID], "; ")
		}
		out.Fields = append(out.Fields, fsState)
	}
	if out.Valid {
		// The hash of the plan init builds from this input. A file can
		// change after the check above; the draft is then not valid.
		hash, err := st.PlanInputHashFrom(sn.host.Getenv, sn.host.Home)
		if err != nil {
			out.Valid = false
			problems = append(problems, formspec.Problem{Section: "Basics", Field: fallbackField, Message: err.Error()})
		} else {
			out.InputHash = "sha256:" + hash
		}
	}
	// A draft that is not valid says why on a field a person can see.
	if !out.Valid && !anyVisibleError(out) {
		for i := range out.Fields {
			if out.Fields[i].ID == fallbackField {
				out.Fields[i].Error = problems[0].Message
			}
		}
	}
	return out, nil
}

// fallbackField shows a problem no nearer visible field can: Mode, which
// says what init does, is always visible.
const fallbackField = "basics.mode"

// place is the visible served field a problem is shown on: its own field;
// else the first visible field of the same section, which is the section's
// main choice (Fleet mode, Tenant network, TLS mode, Storage layout, GPU
// platform); else fallbackField. Field visibility is the form's and is not
// changed to show an error.
func place(fs []formspec.Field, st *formspec.State, p formspec.Problem) string {
	id := home(p.Field)
	section := p.Section
	for _, f := range fs {
		if f.ID == id {
			if f.IsVisible(st) {
				return id
			}
			section = f.Section
		}
	}
	for _, f := range fs {
		if f.Section == section && f.IsVisible(st) {
			return f.ID
		}
	}
	return fallbackField
}

func anyVisibleError(st protocol.SpecState) bool {
	for _, f := range st.Fields {
		if f.Visible && f.Error != "" {
			return true
		}
	}
	return false
}

// checkedFields is the guided form as the terminal installer checks it: the
// served fields, the host fields and the per-host rows of the hosts it names.
func checkedFields(st *formspec.State) []formspec.Field {
	var nodes []string
	if targets, err := st.HostTargets(); err == nil {
		for _, t := range targets {
			nodes = append(nodes, t.ID)
		}
	}
	out := formspec.GuidedForm(st)
	for _, f := range formspec.GuidedNetworkFields(st, nodes).Main {
		if f.Host != "" {
			out = append(out, f)
		}
	}
	return append(out, formspec.GuidedStorageFields(st, nodes).Disks...)
}

// home is the served field a problem is shown on. The plain form's preset is
// the guided form's tenant network.
func home(field string) string {
	if field == "network.preset" {
		return "network.pattern"
	}
	return field
}

func invalid(field, reason, format string, args ...any) *protocol.Error {
	return &protocol.Error{Code: protocol.CodeInvalidParams, Message: fmt.Sprintf(format, args...),
		Data: &protocol.ErrorData{Reason: reason, Field: field}}
}
