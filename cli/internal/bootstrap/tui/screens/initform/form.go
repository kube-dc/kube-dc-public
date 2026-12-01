// Package initform supplies the New Cluster form used by the root Bootstrap
// navigation and standalone init. State maps to the same typed InitOptions as
// flags and versioned input files. Shared validation, planning, and rendering
// remain authoritative. Read-only discovery and review never authorize apply.
//
// The form itself (fields, get and set, visibility, validation, defaults and
// the State-to-InitOptions mapping) lives in the formspec package, which the
// engine protocol serves as well. This package is a client of it: it owns
// presentation, keys, discovery and the other work around the form.
package initform

import (
	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
)

// State collects the raw form answers. It is formspec.State under the name
// this package's callers have always used; the methods below hand the work
// to formspec.
type State formspec.State

// spec is s as the service layer's State.
func (s *State) spec() *formspec.State { return (*formspec.State)(s) }

// Apply maps the collected answers onto InitOptions. Pure — no I/O.
func (s *State) Apply(o *clusterinit.InitOptions) error { return s.spec().Apply(o) }

// FromOptions overlays a (possibly prefilled) InitOptions onto the State.
// See formspec.State.FromOptions.
func (s *State) FromOptions(o *clusterinit.InitOptions) { s.spec().FromOptions(o) }

// EquivalentFlags renders the flag invocation that reproduces this form
// state. See formspec.State.EquivalentFlags.
func (s *State) EquivalentFlags(o *clusterinit.InitOptions) string {
	return s.spec().EquivalentFlags(o)
}

// UnmarshalJSON migrates the former three-slot demo drafts. See
// formspec.State.UnmarshalJSON.
func (s *State) UnmarshalJSON(body []byte) error { return s.spec().UnmarshalJSON(body) }

func shellQuote(s string) string { return formspec.ShellQuote(s) }

func (s *State) storageReplication() string        { return s.spec().StorageReplication() }
func (s *State) storageDevices() map[string]string { return s.spec().StorageDevices() }
func (s *State) setStorageDevice(node, device string) error {
	return s.spec().SetStorageDevice(node, device)
}
func (s *State) storageChoice() string { return s.spec().StorageChoice() }
func (s *State) setNodeInterface(node, nic string) error {
	return s.spec().SetNodeInterface(node, nic)
}
func (s *State) selectPlatformAccess(label string) { s.spec().SelectPlatformAccess(label) }
func (s *State) unresolvedCredentialRef() string   { return s.spec().UnresolvedCredentialRef() }
func (s *State) resolveDroppedCredentialRef(key string) {
	s.spec().ResolveDroppedCredentialRef(key)
}
func (s *State) draftOptions() (*clusterinit.InitOptions, error) { return s.spec().DraftOptions() }
func (s *State) configMap() (map[string]string, error)           { return s.spec().ConfigMap() }
func (s *State) editedConfig(key, value string, remove bool) (State, error) {
	next, err := s.spec().EditedConfig(key, value, remove)
	return State(next), err
}

// Environment keys behind the Certificates rows; see formspec.
const (
	keyTLSMode             = formspec.KeyTLSMode
	keyTLSCert             = formspec.KeyTLSCert
	keyTLSKey              = formspec.KeyTLSKey
	keyTrustedCA           = formspec.KeyTrustedCA
	keyRoute53Zone         = formspec.KeyRoute53Zone
	keyRoute53Region       = formspec.KeyRoute53Region
	keyRoute53AccessKey    = formspec.KeyRoute53AccessKey
	keyRoute53SecretFile   = formspec.KeyRoute53SecretFile
	keyCloudflareZone      = formspec.KeyCloudflareZone
	keyCloudflareTokenFile = formspec.KeyCloudflareTokenFile
)

var platformAccessLabels = formspec.PlatformAccessLabels

// initialState builds the wizard's starting State from o; see
// formspec.InitialState.
func initialState(o *clusterinit.InitOptions) *State { return (*State)(formspec.InitialState(o)) }
