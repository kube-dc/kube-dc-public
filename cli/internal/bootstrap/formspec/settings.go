package formspec

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
)

// DraftFileName is the name the terminal installer saves a draft under (its
// 'S' key), and the name a settings file written for a draft is offered as.
const DraftFileName = "kube-dc-init.draft.env"

// MaxSettingsBytes is the largest settings file ReadSettings reads. A real
// cluster-config.env is tens of kilobytes; the format's own line limit is
// 1 MiB.
const MaxSettingsBytes = 1 << 20

// SettingsError is a settings file ReadSettings or a write refuses. Its
// message names keys, never values: a value can be a credential.
type SettingsError struct {
	// Reason is a stable slug: "too-large", "line-ending",
	// "credential-material" or "invalid-settings" for a file that is read,
	// "does-not-read-back" or "invalid-settings" for one that is written.
	Reason string
	// Message says what is wrong, naming keys only.
	Message string
	// Keys are the keys at fault, when the refusal names any.
	Keys []string
	// Withheld are the values of a file refused for credential material:
	// the values that are credential material, and nothing else. A caller
	// registers them with its redactor and never prints them.
	Withheld []string
}

func (e *SettingsError) Error() string { return e.Message }

// SettingsFile is a settings file a draft was read from, kept so that the
// draft can be written back over it: its lines, comments and order, and
// what the form made of it.
type SettingsFile struct {
	env *config.Env
	// baseline is the form's settings right after reading, as ConfigMap
	// gives them, with the inputs the form did not take from the file at
	// their file values, so that a write removes them unless the draft has
	// them again.
	baseline map[string]string
	restore  bool
	// Ignored are the keys the install does not read from the file, as
	// clusterinit.ImportMap reports them, sorted.
	Ignored []string
	// Notes are what the import read differently from how the file writes
	// it, in the installer's words.
	Notes []string
}

// Keys returns the file's keys in their order, each once.
func (f *SettingsFile) Keys() []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range f.env.Pairs() {
		if !seen[p.Key] {
			seen[p.Key] = true
			out = append(out, p.Key)
		}
	}
	return out
}

// Restore reports whether the file is a saved spec (it carries
// KUBE_DC_INIT_SPEC_VERSION), whose every setting is restored, rather than a
// clone source, which hands on only operator input.
func (f *SettingsFile) Restore() bool { return f.restore }

// ReadSettings reads a settings file as `bootstrap init --config` reads it,
// with no flags and no KUBE_DC_INIT_* environment, and opens the form over it
// as init does: init's flag defaults, the default fleet path under home,
// the file through clusterinit.ImportMap, then InitialState. The parser is
// config.ParseEnv, the one init uses.
//
// Before that, a UTF-8 byte order mark at the start is dropped and CRLF line
// endings are read as LF; a carriage return anywhere else is refused. A file
// with credential material is refused whole (see CredentialMaterial). A key
// that is not a settings key is refused by its position. Every other refusal
// is clusterinit.ValidateInputSpec's, as for init.
//
// Credential file keys that name no regular file here are dropped as the
// form drops them (State.DroppedCredentialRefs).
func ReadSettings(content string, home Home) (*State, *SettingsFile, error) {
	if len(content) > MaxSettingsBytes {
		// Too large to look into: refused unread.
		return nil, nil, &SettingsError{Reason: "too-large", Message: fmt.Sprintf("the settings file is larger than %d bytes", MaxSettingsBytes)}
	}
	text := strings.TrimPrefix(content, "\uFEFF")
	// Credential material is looked for first, so that every refusal below
	// hands it to the caller's redactor.
	secretKeys, withheld := CredentialMaterial(text)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if strings.ContainsRune(text, '\r') {
		return nil, nil, &SettingsError{Reason: "line-ending", Withheld: withheld, Message: "the settings file has a carriage return that does not end a line; save it with LF or CRLF line endings"}
	}
	env, err := config.ParseEnv(strings.NewReader(text))
	if err != nil {
		// The scanner's error names no content.
		return nil, nil, &SettingsError{Reason: "invalid-settings", Withheld: withheld, Message: "the settings file cannot be read: " + err.Error()}
	}
	if len(secretKeys) > 0 {
		return nil, nil, &SettingsError{Reason: "credential-material", Keys: secretKeys, Withheld: withheld,
			Message: fmt.Sprintf("the settings file holds credential material in %s; a settings file holds no secrets: keep credentials in the fleet's encrypted secrets or in the installer's credential files, and leave these keys empty or out",
				strings.Join(secretKeys, ", "))}
	}
	// A key that is not a settings key is refused by its position before
	// init's checks, some of which repeat the key's text.
	for i, p := range env.Pairs() {
		if !settingKey.MatchString(p.Key) {
			return nil, nil, &SettingsError{Reason: "invalid-settings", Message: settingName(p.Key, i) + ": a configuration key uses uppercase letters, digits and underscores"}
		}
	}
	values := env.AsMap()
	if err := clusterinit.ValidateInputSpec(values); err != nil {
		// ValidateInputSpec names keys, never values.
		return nil, nil, &SettingsError{Reason: "invalid-settings", Message: err.Error()}
	}
	o := clusterinit.InitDefaults()
	clusterinit.DefaultFleetRepo(o, home)
	ignored := clusterinit.ImportMap(o, values, func(string) bool { return false })
	st := InitialState(o)
	baseline, err := st.ConfigMap()
	if err != nil {
		return nil, nil, &SettingsError{Reason: "invalid-settings", Message: "the settings file cannot be opened as a form: " + err.Error()}
	}
	for _, k := range st.DroppedCredentialRefs {
		baseline[k] = values[k]
	}
	return st, &SettingsFile{env: env, baseline: baseline, restore: values[clusterinit.KeySpecVersion] == clusterinit.InputSpecVersion,
		Ignored: nonNil(ignored), Notes: nonNil(slices.Clone(o.PrefillNotes))}, nil
}

var settingKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// exportPrefix is what shell and list syntax put before a key.
var exportPrefix = regexp.MustCompile(`^(export|readonly|local|declare)\s+|^-\s*`)

// CredentialMaterial finds what no settings file may hold, in text read as
// lines ended by LF, CRLF or CR: on every line, the last of a key or not, a
// value for a credential key (clusterinit.IsSecretConfigKey), or a
// credential file key that holds a credential instead of naming a file
// (KEY=value, or "export KEY=value"); the same in every KEY=value or
// KEY: value of a comment or of a line without "=", which the parser keeps
// as text; and the body of a PEM block. It returns the names to show,
// which are settings keys and never other text (a line whose key is not
// one is named by its position), at most maxNamed of them, and the values
// to hand to a redactor. No word that is itself a settings key is handed
// on as a value.
func CredentialMaterial(text string) (names, values []string) {
	text = strings.TrimPrefix(text, "\uFEFF")
	env, err := config.ParseEnv(strings.NewReader(strings.ReplaceAll(text, "\r", "\n")))
	if err != nil {
		return nil, nil
	}
	named := map[string]bool{}
	// found registers each value as it is, and each piece of a line's key
	// unless it is itself a settings key, which is no secret and would
	// rewrite every later message that names it.
	found := func(name string, vs []string, keyParts ...string) {
		for _, v := range vs {
			for _, form := range valueForms(v) {
				// A form that is a key's own name (a quoted or decorated
				// key's first word) is no secret, and registering it would
				// rewrite every later message naming the key.
				if !credentialKeyName(form) && !keyShaped.MatchString(form) {
					values = append(values, form)
				}
			}
		}
		for _, k := range keyParts {
			if k = strings.TrimSpace(k); k != "" && !settingKey.MatchString(k) {
				values = append(values, k)
			}
		}
		if !named[name] {
			named[name] = true
			if len(names) < maxNamed {
				names = append(names, name)
			}
		}
	}
	inText := func(where, text string) {
		for _, m := range assignment.FindAllStringSubmatch(text, -1) {
			if k, v := strings.ToUpper(m[1]), unquoteValue(strings.TrimSpace(m[2])); credentialMaterial(k, v) {
				// Named by the key only when the text writes a settings key;
				// a case-folded copy of other text is not repeated.
				name := "a credential in free text " + where
				if settingKey.MatchString(m[1]) {
					name = m[1] + " " + where
				}
				found(name, []string{v, strings.TrimSpace(m[2])}, m[0])
			}
		}
	}
	for i, p := range env.Pairs() {
		key := exportPrefix.ReplaceAllString(p.Key, "")
		if !settingKey.MatchString(key) {
			// "smtp_password=...", "\"GITHUB_TOKEN\"=...", "TOKEN+=...": read
			// the line as free text too.
			inText("(in a line whose key is not a settings key)", p.Key+"="+p.Value)
		}
		lead := leadingWord.FindString(key)
		switch {
		case !settingKey.MatchString(key) && lead != "" && clusterinit.IsSecretConfigKey(strings.ToUpper(lead)):
			// "GITHUB_TOKEN+=...", "TOKEN[0]=...", "SMTP_PASSWORD c2Vj=": a
			// credential key decorated or followed by more text. Everything
			// after the key word may be the secret, the value even empty.
			rest := strings.TrimSpace(strings.TrimPrefix(key, lead))
			vs := []string{p.Value, p.Key + "=" + p.Value}
			if !keyShaped.MatchString(rest) {
				vs = append(vs, rest, rest+"="+p.Value, rest+"=")
			}
			found(settingName(key, i), vs)
		case !credentialMaterial(key, p.Value):
			// A credential can also hide inside another setting's value
			// ("SITE_NOTE=see SMTP_PASSWORD=..."), which is kept as written.
			inText("(inside the value of "+settingName(key, i)+")", p.Value)
		case settingKey.MatchString(key):
			found(key, []string{p.Value})
		default:
			// "SMTP_PASSWORD part=rest": the text before "=" is not a key and
			// may be part of the secret.
			vs := []string{p.Value}
			for _, piece := range []string{p.Key, p.Key + "=" + p.Value} {
				if !credentialKeyName(piece) {
					vs = append(vs, piece)
				}
			}
			if f := strings.Fields(key); len(f) > 1 {
				rest := strings.TrimSpace(strings.TrimPrefix(key, f[0]))
				for _, piece := range []string{rest, rest + "=" + p.Value} {
					if !credentialKeyName(piece) {
						vs = append(vs, piece)
					}
				}
			}
			found(settingName(key, i), vs)
		}
	}
	// A PEM block: an armor line, then base64 lines up to its END line or
	// the first line that is not base64. Its body lines are text to the
	// parser, with or without a leading "#".
	inPEM := false
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		// A block on one line, or written with escaped line breaks inside
		// a value.
		inline := false
		for _, m := range pemInline.FindAllStringSubmatch(line, -1) {
			if runs := pemRun.FindAllString(strings.ReplaceAll(m[1], `\n`, "\n"), -1); len(runs) > 0 {
				found("a PEM block", runs)
				inline = true
			}
		}
		bare := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		switch {
		case inline:
		case pemArmor.MatchString(bare):
			inPEM = !strings.Contains(bare, "-----END ")
		case inPEM && (bare == "" || pemHeader.MatchString(bare)):
			// Armor headers (Proc-Type, DEK-Info, Comment) and the blank
			// line after them stay inside the block.
		case inPEM && pemBody.MatchString(bare):
			found("a PEM block", []string{bare})
		default:
			inPEM = false
		}
	}
	for _, line := range env.Comments() {
		trimmed := strings.TrimSpace(line)
		inText("(in a comment or a line without =)", line)
		// "SMTP_PASSWORD hunter2": a line without "=" that starts with a
		// credential key.
		text := exportPrefix.ReplaceAllString(strings.TrimLeft(trimmed, "# \t"), "")
		if f := strings.Fields(text); len(f) > 1 && clusterinit.IsSecretConfigKey(strings.TrimSuffix(f[0], ":")) && settingKey.MatchString(strings.TrimSuffix(f[0], ":")) {
			rest := strings.TrimSpace(strings.TrimPrefix(text, f[0]))
			if keyShaped.MatchString(rest) {
				// "SMTP_PASSWORD SMTP_USERNAME" names another key; it is no
				// secret, and registering it would rewrite every message
				// naming that key.
				continue
			}
			found(strings.TrimSuffix(f[0], ":")+" (in a comment or a line without =)", []string{rest})
		}
	}
	return names, values
}

// valueForms are the forms a value may be echoed in: as written, without
// an inline comment ("x  # rotated"), without its quotes, and its first
// word.
func valueForms(v string) []string {
	var out []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	add(v)
	cut := v
	if i := inlineComment.FindStringIndex(v); i != nil {
		cut = v[:i[0]]
	}
	add(cut)
	add(unquoteValue(strings.TrimSpace(cut)))
	if f := strings.Fields(cut); len(f) > 0 {
		add(strings.Trim(f[0], `"'`))
	}
	return out
}

var (
	inlineComment = regexp.MustCompile(`\s+#`)
	leadingWord   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*`)
	// keyShaped is a settings key with an underscore: the shape of a key's
	// name, not of a generated secret.
	keyShaped = regexp.MustCompile(`^[A-Z][A-Z0-9]*_[A-Z0-9_]*$`)
)

// credentialKeyName reports a credential key's own name, which is no
// secret: registering it would rewrite every later message naming the key.
func credentialKeyName(s string) bool {
	s = strings.TrimSpace(s)
	return settingKey.MatchString(s) && clusterinit.IsSecretConfigKey(s)
}

// settingName names a setting by its key when that is a settings key, and
// by its position otherwise: other text may be part of a secret.
func settingName(key string, i int) string {
	if settingKey.MatchString(key) {
		return key
	}
	return fmt.Sprintf("setting %d, whose key is not a settings key", i+1)
}

var (
	// Labels of keys, certificates and PGP armor, not of any banner.
	pemArmor  = regexp.MustCompile(`^.*-----(BEGIN|END) [A-Z0-9 ]*(KEY|CERTIFICATE|PGP [A-Z ]+|KEY BLOCK|MESSAGE)-----\s*$`)
	pemInline = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*(?:KEY|CERTIFICATE|PGP [A-Z ]+|MESSAGE)-----(.*?)-----END [A-Z0-9 ]*(?:KEY|CERTIFICATE|PGP [A-Z ]+|MESSAGE)-----`)
	pemHeader = regexp.MustCompile(`^[A-Za-z][A-Za-z-]*: `)
	pemBody   = regexp.MustCompile(`^([A-Za-z0-9+/]{4,}={0,2}|=[A-Za-z0-9+/]{4})$`)
	pemRun    = regexp.MustCompile(`[A-Za-z0-9+/=]{16,}`)
)

// assignment is KEY=value or KEY: value inside free text.
var assignment = regexp.MustCompile(`\b([A-Za-z][A-Za-z0-9_]*)["']?(?:\[[^\]]*\])?\s*(?:[+?:]?=|:)\s*("[^"]*"|'[^']*'|[^\s,;{}\[\]()]+)`)

// maxNamed is how many keys a refusal names.
const maxNamed = 10

// credentialMaterial reports a value no settings file may hold: a value for
// a credential key, or a credential file key that holds a credential
// instead of naming a file (the installer's own rule for it).
func credentialMaterial(key, value string) bool {
	v := strings.TrimSpace(value)
	switch {
	case v == "":
		return false
	case clusterinit.IsSecretConfigKey(key):
		return true
	case clusterinit.IsCredentialFileKey(key):
		return clusterinit.ValidateInputSpec(map[string]string{key: value}) != nil
	}
	return false
}

// unquoteValue strips one pair of matching quotes, as the parser does.
func unquoteValue(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Written is a settings file WriteSettings wrote.
type Written struct {
	// Content is the file, with LF line endings.
	Content string
	// Dropped are the keys of the file read that Content leaves out although
	// the draft did not remove them, in the file's order.
	Dropped []string
	// SavedSpec is true when the file read was a clone source and Content is
	// a saved spec, because a clone source could not hold the draft.
	SavedSpec bool
}

// WriteSettings returns the settings file for st, one that ReadSettings and
// `bootstrap init --config` read back as st's settings (ConfigMap), and the
// keys of f it had to leave out although st did not remove them.
//
// Without a file (f nil) it is the file the terminal installer saves for st
// (clusterinit.RenderSpec, its 'S' key and --save-config).
//
// Over a file it keeps the file as it was read, lines, comments, blank lines
// and order, and changes only the lines of settings st changed: a changed
// setting is rewritten in place (every line of a key the file has twice is
// one setting, and its last line is the one that is read), a removed one is
// deleted, a new one is added at the end in the installer's order. When that
// does not read back as st, which happens when one setting is written as
// several keys whose numbering moved (CEPH_NODE_<n>), every line of the
// file's form settings is rewritten in the installer's form; settings st did
// not change are still not added. When that does not read back
// either, which happens when the file is a clone source and st sets a value
// such a file does not hand on (a key clusterinit.ImportMap ignores without
// KUBE_DC_INIT_SPEC_VERSION), the file becomes a saved spec: it gets
// KUBE_DC_INIT_SPEC_VERSION, and every key st does not hold is left out,
// because a saved spec restores it; the keys left out that st did not
// remove are returned.
//
// A file that would not read back as st in any of these forms is refused
// with a *SettingsError that names the keys that differ.
func (f *SettingsFile) WriteSettings(st *State, home Home, keep func(key string) bool) (Written, error) {
	want, err := st.ConfigMap()
	if err != nil {
		return Written{}, &SettingsError{Reason: "invalid-settings", Message: "the draft cannot be written as a settings file: " + err.Error()}
	}
	// A value the form stores with its error may be one no settings file
	// can hold. ValidateInputSpec names keys, never values.
	if err := clusterinit.ValidateInputSpec(want); err != nil {
		return Written{}, &SettingsError{Reason: "invalid-settings", Message: "the draft cannot be written as a settings file until this is corrected: " + err.Error()}
	}
	if f == nil {
		o, err := st.DraftOptions()
		if err != nil {
			return Written{}, &SettingsError{Reason: "invalid-settings", Message: "the draft cannot be written as a settings file: " + err.Error()}
		}
		out, err := clusterinit.RenderSpec(o)
		if err != nil {
			// RenderSpec validates with ValidateInputSpec, which names keys.
			return Written{}, &SettingsError{Reason: "invalid-settings", Message: err.Error()}
		}
		if err := readsBack(out, want, home); err != nil {
			return Written{}, err
		}
		return Written{Content: out, Dropped: []string{}}, nil
	}
	// A credential file path the form dropped on reading, and that the
	// selected mode does not use, is not written back; say so. One the mode
	// uses is the caller's to refuse (State.UnresolvedCredentialRef).
	unused := []string{}
	for _, k := range f.Keys() {
		if slices.Contains(st.DroppedCredentialRefs, k) {
			unused = append(unused, k)
		}
	}
	var rewrite map[string]bool
	for range 2 {
		e := f.env.Clone()
		f.patch(e, want, rewrite, keep)
		out := e.RenderVerbatim()
		err := readsBack(out, want, home)
		if err == nil {
			return Written{Content: out, Dropped: unused}, nil
		}
		// Rewrite only what did not read back, and the whole family of
		// numbered storage slots when one of them did not.
		rewrite = map[string]bool{}
		var se *SettingsError
		if errors.As(err, &se) {
			for _, k := range se.Keys {
				rewrite[k] = true
				if cephSlot.MatchString(k) {
					rewrite[cephSlotFamily] = true
				}
			}
			if len(se.Keys) == 0 {
				// The file did not read at all, which a gap in the storage
				// slots does (a slot without its device).
				rewrite[cephSlotFamily] = true
			}
		}
	}
	e := f.env.Clone()
	dropped := f.savedSpec(e, want)
	out := e.RenderVerbatim()
	if err := readsBack(out, want, home); err != nil {
		return Written{}, err
	}
	for _, k := range unused {
		if !slices.Contains(dropped, k) {
			dropped = append(dropped, k)
		}
	}
	order := map[string]int{}
	for i, k := range f.Keys() {
		order[k] = i
	}
	slices.SortStableFunc(dropped, func(a, b string) int { return order[a] - order[b] })
	return Written{Content: out, Dropped: dropped, SavedSpec: !f.restore}, nil
}

// aliases are settings the form writes under one key that a file may write
// under another: the node-egress switch is install-only, and a live
// cluster-config.env spells it without the prefix.
var aliases = map[string]string{clusterinit.KeyNodeEgress: "EXT_NET_NODE_EGRESS_ENABLED"}

// canonical is aliases the other way round.
var canonical = map[string]string{"EXT_NET_NODE_EGRESS_ENABLED": clusterinit.KeyNodeEgress}

func wantsSlots(want map[string]string) bool {
	for k := range want {
		if cephSlot.MatchString(k) {
			return true
		}
	}
	return false
}

var cephSlot = regexp.MustCompile(`^CEPH_NODE_[0-9]+(_DEVICE)?$`)

const cephSlotFamily = "CEPH_NODE_<n>"

// pinKeys hold host-key pins. A file that writes one twice has a line no
// reader reads and no person was shown; it is never written back.
var pinKeys = map[string]bool{clusterinit.KeySSHHostKeySHA256: true, clusterinit.KeyNodeSSHHostKeys: true}

// lines counts the lines of key in the file.
func (f *SettingsFile) lines(key string) int {
	n := 0
	for _, p := range f.env.Pairs() {
		if p.Key == key {
			n++
		}
	}
	return n
}

// setOne writes key as one line holding value, in the place of its last
// line.
func (f *SettingsFile) setOne(e *config.Env, key, value string) {
	e.SetSingle(key, value)
}

// patch writes want over e. A setting whose value st did not change from
// the file's (baseline) keeps its lines, or stays out of the file, unless
// rewrite names it (or names cephSlotFamily and it is a storage slot): then
// it is written in the installer's form where its line does not read as
// want, or added. A pin key written twice is always written as one line.
// Nothing makes a clone source a saved spec here: KUBE_DC_INIT_SPEC_VERSION
// is never a key that reads back differently.
func (f *SettingsFile) patch(e *config.Env, want map[string]string, rewrite map[string]bool, keep func(string) bool) {
	keys := map[string]string{}
	maps.Copy(keys, f.baseline)
	maps.Copy(keys, want)
	for k := range rewrite {
		// A key that did not read back may be one only the file holds.
		if _, inFile := e.Get(k); inFile {
			keys[k] = ""
		}
	}
	for k := range pinKeys {
		// A pin key written twice is looked at even when its last line,
		// the one read, is empty: the other line is a pin no one saw.
		if f.lines(k) > 1 {
			keys[k] = ""
		}
	}
	if rewrite[cephSlotFamily] {
		// The slots are written again from want: the file's own slots
		// want does not hold go, wherever their numbers were.
		for _, k := range f.Keys() {
			if _, ok := want[k]; cephSlot.MatchString(k) && !ok {
				e.Delete(k)
			}
		}
	}
	for _, k := range clusterinit.SpecOrderedKeys(keys) {
		b, inBase := f.baseline[k]
		w, inWant := want[k]
		again := rewrite[k] || (rewrite[cephSlotFamily] && cephSlot.MatchString(k))
		twice := pinKeys[k] && f.lines(k) > 1
		if inBase == inWant && b == w && !twice && !again {
			continue
		}
		if alias, ok := aliases[k]; ok && f.restore && (!inBase || !inWant || b != w) {
			// The form writes this setting under its own key; a line of the
			// other spelling would contradict it.
			e.Delete(alias)
		}
		if !inWant {
			// A key the caller promised to write back as read (one the import
			// listed as preserved) stays while the file reads back: the form
			// left it out without the person removing it.
			if keep == nil || !keep(k) || again {
				e.Delete(k)
			}
			continue
		}
		if cur, ok := e.Get(k); ok && strings.TrimSpace(cur) == w && !twice {
			continue
		}
		f.setOne(e, k, w)
	}
}

// savedSpec makes e a saved spec of want: the version key, the lines of keys
// want holds, rewritten where they do not read as want, and want's other keys
// at the end. It returns the keys it removed that st did not remove.
func (f *SettingsFile) savedSpec(e *config.Env, want map[string]string) []string {
	dropped := []string{}
	for _, k := range f.Keys() {
		if _, ok := want[k]; ok {
			continue
		}
		e.Delete(k)
		// Storage slots are renumbered, not dropped, when want holds the
		// slots: what they hold is there under the installer's numbers. A
		// setting's other spelling is not dropped when want holds it.
		_, removedByDraft := f.baseline[k]
		renumbered := cephSlot.MatchString(k) && wantsSlots(want)
		_, spelled := want[canonical[k]]
		if !removedByDraft && !renumbered && !(canonical[k] != "" && spelled) {
			dropped = append(dropped, k)
		}
	}
	for _, k := range clusterinit.SpecOrderedKeys(want) {
		if cur, ok := e.Get(k); !ok || strings.TrimSpace(cur) != want[k] || f.lines(k) > 1 {
			f.setOne(e, k, want[k])
		}
	}
	return dropped
}

// readsBack checks that content reads back as want. A credential file key
// that names no regular file here is dropped by the read; it is compared as
// the file writes it, because the file is what is checked.
func readsBack(content string, want map[string]string, home Home) error {
	_, file, err := ReadSettings(content, home)
	if err != nil {
		var se *SettingsError
		if errors.As(err, &se) && se.Reason == "credential-material" {
			return &SettingsError{Reason: "does-not-read-back", Keys: se.Keys,
				Message: "the draft cannot be written as a settings file: " + strings.Join(se.Keys, ", ") + " would hold credential material"}
		}
		return &SettingsError{Reason: "does-not-read-back", Message: "the draft cannot be written as a settings file that reads back: " + err.Error()}
	}
	got := file.baseline
	var diff []string
	keys := map[string]string{}
	maps.Copy(keys, got)
	maps.Copy(keys, want)
	// A draft without a fleet path plans with the default one under home,
	// which is what reading the file fills in.
	def := clusterinit.InitDefaults()
	def.FleetMode = clusterinit.FleetMode(want[clusterinit.KeyFleetMode])
	clusterinit.DefaultFleetRepo(def, home)
	for _, k := range clusterinit.SpecOrderedKeys(keys) {
		g, inGot := got[k]
		w, inWant := want[k]
		// existing-fleet has no default path: there the empty draft path
		// and the one the read fills in differ.
		if k == clusterinit.KeyRepo && !inWant && inGot && def.Repo != "" && g == def.Repo {
			continue
		}
		if inGot != inWant || g != w {
			diff = append(diff, k)
		}
	}
	if len(diff) > 0 {
		return &SettingsError{Reason: "does-not-read-back", Keys: diff,
			Message: "the draft cannot be written as a settings file that reads back as the same draft: " + strings.Join(diff, ", ") + " would read back differently"}
	}
	return nil
}
