package formspec

import (
	"errors"
	"strings"
	"unicode"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// ErrControlCharacter is the error of a text value with a control character.
var ErrControlCharacter = errors.New("must be one line without control characters")

// FieldError is what is wrong with the value of one text field: "required"
// for an empty required value, the validator's message for a value it
// refuses, or "" when the value is acceptable. Visibility is the caller's
// concern; other kinds have no error of their own.
//
// A value with a control character (a tab, a line break, any other) is
// refused whatever the field, with the settings file's own rule: no front end
// may hold a value the settings file cannot. The terminal installer's editor
// already turns a typed or pasted tab or line break into a space; this
// catches a value that reaches the form another way, such as the engine or a
// draft file.
func FieldError(f Field, s *State) string {
	if f.Kind != KindText || f.Get == nil {
		return ""
	}
	raw := f.Get(s)
	if strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return ErrControlCharacter.Error()
	}
	v := strings.TrimSpace(raw)
	if f.Required && v == "" {
		return "required"
	}
	if v != "" && f.Validate != nil {
		if err := f.Validate(v); err != nil {
			return err.Error()
		}
	}
	return ""
}

// Problem is one thing that keeps the form from being applied. Section is
// the section title it belongs to, Field the ID of the field it is about
// ("" for one that is about the section as a whole), and Message says what
// is wrong.
type Problem struct {
	Section string
	Field   string
	Message string
	label   string
}

// String is the form a person reads: "Section/Label: message" for a field,
// "Section: message" for the rest.
func (p Problem) String() string { return p.label + p.Message }

// Problems lists everything that keeps s from being applied with the given
// fields: one entry per visible text field that is empty and required or
// refused by its validator, in field order, then the checks across fields.
func Problems(s *State, fields []Field) []Problem {
	var out []Problem
	for _, f := range fields {
		if f.Kind != KindText || !f.IsVisible(s) {
			continue
		}
		if msg := FieldError(f, s); msg != "" {
			out = append(out, Problem{Section: f.Section, Field: f.ID, Message: msg, label: f.Section + "/" + f.Label + ": "})
		}
	}
	section := func(name, home, msg string) {
		out = append(out, Problem{Section: name, Field: home, Message: msg, label: name + ": "})
	}
	// Object-storage disabled needs explicit consent.
	if s.OSMode == string(clusterinit.RookDisabled) && !s.DisabledConsent {
		section("Storage", "storage.disabled-consent", "disabled requires the consent toggle")
	}
	// Preset-required keys the panel has no dedicated Required flag for
	// (e.g. EXT_PUBLIC_* for cloud+public-vlan, EXT_NET_* for cloud-vlan) —
	// surface them here so "ready" is HONEST and Apply won't fail later at
	// ValidatePresetRequiredKeys. Best-effort: Apply's consent error is
	// tolerated; scratch is fully populated regardless.
	scratch := &clusterinit.InitOptions{}
	if err := s.Apply(scratch); err != nil {
		section("Accelerators", "accelerators.gpu-platform", err.Error())
	} else if err := clusterinit.ValidateGPUConfig(scratch); err != nil {
		section("Accelerators", "accelerators.gpu-platform", err.Error())
	}
	if err := clusterinit.ValidatePresetRequiredKeys(scratch); err != nil {
		section("Network", "network.preset", err.Error())
	}
	if err := clusterinit.ValidateTLSMode(scratch.TLSMode, scratch.TLSCert, scratch.TLSKey); err != nil {
		section("Certificates", "certificates.tls-mode", err.Error())
	} else if err := clusterinit.ValidateDNS01Inputs(scratch); err != nil {
		section("Certificates", "certificates.tls-mode", err.Error())
	} else if s.cloudflareWildcardZoneMissing() {
		section("Certificates", "certificates.dns01-cloudflare-zone", "Cloudflare DNS-01 with acme covers the wildcard only and needs the Cloudflare zone")
	}
	for _, k := range s.DroppedCredentialRefs {
		if s.CredentialKeyApplies(k) {
			section("Certificates", credentialFieldID(k), k+" from the prefill is not a file on this workstation; enter its path again, or clear it")
		}
	}
	return out
}

// ValidationErrors is Problems as a person reads them.
func ValidationErrors(s *State, fields []Field) []string {
	var errs []string
	for _, p := range Problems(s, fields) {
		errs = append(errs, p.String())
	}
	return errs
}

// credentialFieldID is the Certificates field that edits a credential file
// key.
func credentialFieldID(key string) string {
	for _, f := range Fields() {
		if f.Section == "Certificates" && f.ConfigKey == key {
			return f.ID
		}
	}
	return "certificates.tls-mode"
}
