package formspec

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// Environment keys behind the Certificates rows: exactly what ExportMap
// writes and ImportMap reads for the TLS flags, so a value set in a row and
// one set in the environment editor or --config are the same input.
const (
	KeyTLSMode             = "TLS_MODE"
	KeyTLSCert             = clusterinit.InitPrefix + "TLS_CERT"
	KeyTLSKey              = clusterinit.InitPrefix + "TLS_KEY"
	KeyTrustedCA           = clusterinit.InitPrefix + "TRUSTED_CA_BUNDLE"
	KeyRoute53Zone         = "DNS01_ROUTE53_ZONE_ID"
	KeyRoute53Region       = "DNS01_ROUTE53_REGION"
	KeyRoute53AccessKey    = "DNS01_ROUTE53_ACCESS_KEY_ID"
	KeyRoute53SecretFile   = clusterinit.InitPrefix + "DNS01_ROUTE53_SECRET_KEY_FILE"
	KeyCloudflareZone      = "DNS01_CLOUDFLARE_ZONE"
	KeyCloudflareTokenFile = clusterinit.InitPrefix + "DNS01_CLOUDFLARE_API_TOKEN_FILE"
)

// TLSMode is the selected platform TLS mode; an absent key is the acme default.
func (s *State) TLSMode() string {
	if m := strings.TrimSpace(s.RetainedInputs[KeyTLSMode]); m != "" {
		return m
	}
	return clusterinit.TLSModeACME
}

// setRetainedInput writes one retained environment input. Copy-on-write:
// State values are copied by the panel and the editor, and an earlier copy
// must not change with this one.
func (s *State) setRetainedInput(key, value string) {
	next := make(map[string]string, len(s.RetainedInputs)+1)
	for k, v := range s.RetainedInputs {
		next[k] = v
	}
	if v := strings.TrimSpace(value); v == "" {
		delete(next, key)
	} else {
		next[key] = v
	}
	s.RetainedInputs = next
	s.retainedEdited = true
}

func retainedGet(key string) func(*State) string {
	return func(s *State) string { return s.RetainedInputs[key] }
}

// retainedSet writes a row's input. An explicit edit, clearing included,
// resolves a dropped-prefill marker for that key: the operator decided.
func retainedSet(key string) func(*State, string) {
	return func(s *State, v string) {
		s.setRetainedInput(key, v)
		s.ResolveDroppedCredentialRef(key)
	}
}

// ResolveDroppedCredentialRef forgets the dropped-prefill marker of key.
func (s *State) ResolveDroppedCredentialRef(key string) {
	kept := s.DroppedCredentialRefs[:0:0]
	for _, k := range s.DroppedCredentialRefs {
		if k != key {
			kept = append(kept, k)
		}
	}
	s.DroppedCredentialRefs = kept
}

// UnresolvedCredentialRef is the first dropped prefill the selected mode
// still uses, or "".
func (s *State) UnresolvedCredentialRef() string {
	for _, k := range s.DroppedCredentialRefs {
		if s.CredentialKeyApplies(k) {
			return k
		}
	}
	return ""
}

func tlsModeIs(mode string) func(*State) bool {
	return func(s *State) bool { return s.TLSMode() == mode }
}

// SetTLSMode selects a mode and drops the inputs only another mode uses, so a
// hidden row cannot block Review or reach init. The CA bundle stays: it is
// independent of the mode. Cloudflare inputs stay under acme, where they add
// DNS-01 for the wildcard only.
func (s *State) SetTLSMode(mode string) {
	if mode == clusterinit.TLSModeACME {
		mode = ""
	}
	s.setRetainedInput(KeyTLSMode, mode)
	if mode != clusterinit.TLSModeBYOWildcard {
		s.setRetainedInput(KeyTLSCert, "")
		s.setRetainedInput(KeyTLSKey, "")
	}
	if mode != clusterinit.TLSModeACMEDNS01Route53 {
		for _, k := range []string{KeyRoute53Zone, KeyRoute53Region, KeyRoute53AccessKey, KeyRoute53SecretFile} {
			s.setRetainedInput(k, "")
		}
	}
	if mode != "" && mode != clusterinit.TLSModeACMEDNS01Cloudflare {
		s.setRetainedInput(KeyCloudflareZone, "")
		s.setRetainedInput(KeyCloudflareTokenFile, "")
	}
}

func cloudflareRows(s *State) bool {
	m := s.TLSMode()
	return m == clusterinit.TLSModeACME || m == clusterinit.TLSModeACMEDNS01Cloudflare
}

// ValidateCredentialFile accepts the absolute path of an existing regular
// file only. Certificates, keys and tokens are referenced, never pasted: a
// pasted value would be shown on screen and saved into the draft, and it is
// never the name of an existing file. init reads these files on this
// workstation, so they must exist here.
func ValidateCredentialFile(v string) error {
	if !strings.HasPrefix(v, "/") || strings.ContainsAny(v, " \t\r\n") {
		return fmt.Errorf("enter the absolute path of the file, not its contents")
	}
	if fi, err := os.Stat(v); err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf("no such file on this workstation")
	}
	return nil
}

// cloudflareWildcardZoneMissing mirrors LoadDNS01Cloudflare: under acme,
// Cloudflare DNS-01 serves the wildcard only and needs the zone as its
// explicit opt-in.
func (s *State) cloudflareWildcardZoneMissing() bool {
	return s.TLSMode() == clusterinit.TLSModeACME &&
		strings.TrimSpace(s.RetainedInputs[KeyCloudflareTokenFile]) != "" &&
		strings.TrimSpace(s.RetainedInputs[KeyCloudflareZone]) == ""
}

// dropUnverifiedCredentialRefs removes credential file references that do
// not name an existing regular file on this workstation. A prefill (a
// --config file, KUBE_DC_INIT_* or flags) could carry a pasted secret in such
// a key; the panel must neither display nor save it. init reads these files
// here, so a path valid only elsewhere has to be entered again anyway.
func (s *State) dropUnverifiedCredentialRefs() {
	s.DroppedCredentialRefs = nil
	var keys []string
	for k, v := range s.RetainedInputs {
		if clusterinit.IsCredentialFileKey(k) && strings.TrimSpace(v) != "" && ValidateCredentialFile(v) != nil {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return
	}
	sort.Strings(keys)
	for _, k := range keys {
		s.setRetainedInput(k, "")
	}
	s.DroppedCredentialRefs = keys
}

// CredentialKeyApplies reports whether a credential file key is used by the
// selected TLS mode; a dropped prefill of an unused key needs no re-entry.
func (s *State) CredentialKeyApplies(k string) bool {
	switch k {
	case KeyTLSCert, KeyTLSKey:
		return s.TLSMode() == clusterinit.TLSModeBYOWildcard
	case KeyRoute53SecretFile:
		return s.TLSMode() == clusterinit.TLSModeACMEDNS01Route53
	case KeyCloudflareTokenFile:
		return cloudflareRows(s)
	}
	return true // the private CA bundle applies to every mode
}

// carryDroppedCredentialRefs keeps the unresolved drop markers of prev across
// an environment-editor rebuild, except for the key just edited or removed.
func (s *State) carryDroppedCredentialRefs(prev []string, edited string) {
	seen := map[string]bool{}
	for _, k := range s.DroppedCredentialRefs {
		seen[k] = true
	}
	for _, k := range prev {
		if k != edited && !seen[k] {
			s.DroppedCredentialRefs = append(s.DroppedCredentialRefs, k)
			seen[k] = true
		}
	}
	sort.Strings(s.DroppedCredentialRefs)
}
