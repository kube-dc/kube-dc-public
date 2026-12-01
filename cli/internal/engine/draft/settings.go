package draft

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// SpecImport replaces the draft with a settings file, read as
// `bootstrap init --config` reads it (formspec.ReadSettings).
//
// A file is not a person, so it cannot trust a host: a pin it carries is
// applied only when the session already held that pin for the same SSH
// target (Session.pins). Every other pin is left out of the
// draft and listed in the answer, for a person to apply with hosts.trust. A
// file cannot take a pin away either: a host the file declares at a target
// the session holds a pin for gets that pin, whatever the file says. Nothing else a person
// decides comes from a file either: the consent to run without object
// storage is the form's own and starts unset, as it does for init.
func (s *Session) SpecImport(_ context.Context, p protocol.SpecImportParams) (protocol.SpecImportResult, error) {
	s.mu.Lock()
	if err := s.current(p.Revision); err != nil {
		s.mu.Unlock()
		// Refused before it is read, the file's credentials still go to
		// the redactor, as on every other refusal.
		if len(p.Content) <= formspec.MaxSettingsBytes {
			_, values := formspec.CredentialMaterial(p.Content)
			s.redact(values...)
		}
		return protocol.SpecImportResult{}, err
	}
	prev, host := s.st.Clone(), s.host
	held := map[string]string{} // the pin a person confirmed, by endpoint
	for e, pin := range s.pins {
		held[e] = pin
	}
	s.mu.Unlock()

	// The file is read, and the files it names are looked at, outside the
	// lock.
	st, file, err := formspec.ReadSettings(p.Content, host.Home)
	if err != nil {
		var se *formspec.SettingsError
		if !errors.As(err, &se) {
			return protocol.SpecImportResult{}, err
		}
		s.redact(se.Withheld...)
		return protocol.SpecImportResult{}, invalid("content", se.Reason, "params.content: %s", se.Message)
	}
	// The primary's management address is what inspecting it found, not a
	// setting: it stays while the file names the same host at the same
	// target.
	if prev.SSHHost != "" && st.SSHHost == prev.SSHHost && st.HostID == prev.HostID {
		st.ManagementAddress = prev.ManagementAddress
	}
	unconfirmed := []protocol.HostKeyPin{}
	for _, h := range st.UnpinHostKeys(func(h formspec.Host) bool {
		// A NODE=pin entry for the primary's own node is a second pin for
		// it, which no reader takes: never kept.
		if !h.Primary && h.ID != "" && h.ID == st.HostID {
			return false
		}
		return h.SSHTarget != "" && held[endpoint(h.SSHTarget)] == h.HostKeySHA256
	}) {
		pin := protocol.HostKeyPin{HostID: h.ID, SSHTarget: h.SSHTarget, FingerprintSHA256: h.HostKeySHA256}
		// A file whose pin differs from the one a person confirmed for the
		// same host and target does not take that pin away: the draft keeps
		// it, so hosts.trust of the file's key is a mismatch, as it is
		// without the file.
		// Not for an entry of the primary's own node, which names the
		// primary by ID: re-pinning by ID would pin the primary with an
		// agent's key.
		if confirmed, ok := held[endpoint(h.SSHTarget)]; ok && h.SSHTarget != "" && !(!h.Primary && h.ID == st.HostID) {
			if st.PinHostKey(h.ID, h.SSHTarget, confirmed) == nil {
				pin.PinnedFingerprintSHA256 = confirmed
			}
		}
		unconfirmed = append(unconfirmed, pin)
	}

	s.mu.Lock()
	if err := s.current(p.Revision); err != nil {
		// The draft changed while the file was read.
		s.mu.Unlock()
		return protocol.SpecImportResult{}, err
	}
	// An import replaces the file export writes over even when it changes
	// no setting, so it always makes a new revision: a front end that read
	// the draft before it is stale.
	before := s.revision
	s.commit(st)
	if s.revision == before {
		s.revision++
	}
	s.file = file
	sn := s.snapshotLocked()
	s.mu.Unlock()

	state, err := render(sn)
	if err != nil {
		return protocol.SpecImportResult{}, err
	}
	return protocol.SpecImportResult{State: state, PreservedKeys: preserved(st, file), IgnoredKeys: file.Ignored,
		Notes: file.Notes, UnconfirmedHostKeys: unconfirmed}, nil
}

// SpecExport writes the draft as a settings file (formspec.WriteSettings):
// after spec.import, over the imported file.
func (s *Session) SpecExport(_ context.Context, _ protocol.SpecExportParams) (protocol.SpecExportResult, error) {
	s.mu.Lock()
	sn, file := s.snapshotLocked(), s.file
	s.mu.Unlock()
	if k := sn.st.UnresolvedCredentialRef(); k != "" {
		// The terminal installer refuses to save its draft here too: the
		// file would lose the input without a trace.
		return protocol.SpecExportResult{}, &protocol.Error{Code: protocol.CodeBlocked,
			Message: fmt.Sprintf("enter the path for %s (Certificates), or clear it, first: the imported path names no file on the engine host", k),
			Data:    &protocol.ErrorData{Reason: "credential-file-unresolved", Field: configField(sn.st, k)}}
	}
	// The keys spec.import listed as preserved are written back as read.
	form := formKeys(sn.st)
	written, err := file.WriteSettings(sn.st, sn.host.Home, func(k string) bool { return !form(k) })
	if err != nil {
		var se *formspec.SettingsError
		if !errors.As(err, &se) {
			return protocol.SpecExportResult{}, err
		}
		return protocol.SpecExportResult{}, &protocol.Error{Code: protocol.CodeBlocked, Message: se.Message,
			Data: &protocol.ErrorData{Reason: se.Reason}}
	}
	if s.front != nil && s.front.Redacts(written.Content) {
		// The connection would replace a value it holds as a secret, and the
		// front end would save a file that reads as another draft. The value
		// is not named.
		return protocol.SpecExportResult{}, &protocol.Error{Code: protocol.CodeBlocked,
			Message: "the settings file holds a value this connection keeps secret, so it would arrive changed; change that setting, or export on a new connection",
			Data:    &protocol.ErrorData{Reason: "redacted-content"}}
	}
	return protocol.SpecExportResult{Format: protocol.FormatEnv, Revision: sn.revision, FileName: formspec.DraftFileName, Content: written.Content,
		DroppedKeys: written.Dropped, SavedSpec: written.SavedSpec}, nil
}

// configField is the served field that writes key, or "".
func configField(st *formspec.State, key string) string {
	for _, f := range fields(st) {
		if f.ConfigKey == key {
			return f.ID
		}
	}
	return ""
}

// redact registers values with the connection's redactor, when the session
// has a connection. They come from a settings file the session refuses, and
// the session keeps no copy of them: when the redactor holds as many values
// as it may and takes none of these, the refusal is the same, and nothing the
// session sends holds them.
func (s *Session) redact(values ...string) {
	if s.front != nil && len(values) > 0 {
		_ = s.front.Redact(values...)
	}
}

// fieldlessKeys are the settings keys of the served fields that write more
// than one key, or none of their own, and so have no ConfigKey: the keys the
// field reads and writes, derived ones included (the platform access choice
// writes the Envoy Service keys; the GPU platform writes every GPU_ switch).
// A test fails while a served field without a ConfigKey is missing here, and
// another while an edit rewrites a key preservedKeys lists.
var fieldlessKeys = map[string][]string{
	"network.pattern":               {clusterinit.KeyPreset, "DEFAULT_GW_NETWORK_TYPE", "DEFAULT_EIP_NETWORK_TYPE", "DEFAULT_FIP_NETWORK_TYPE", "DEFAULT_SVC_LB_NETWORK_TYPE"},
	"network.ingress-address-layer": {"INGRESS_ADDRESS_LAYER", "INGRESS_MODE", "METALLB_MODE", "ENVOY_SERVICE_TYPE", "ENVOY_LB_CLASS", "ENVOY_TRAFFIC_POLICY"},
	"certificates.tls-mode":         {"TLS_MODE"},
	"storage.layout":                {"OBJECT_STORAGE_MODE"},
	"storage.disabled-consent":      {},
	"accelerators.gpu-platform": {clusterinit.KeyGPUPlatform, "GPU_ENABLED", "GPU_CATALOG_ENABLED", "GPU_BILLING_ELIGIBLE",
		"GPU_SHARED_CREATION_ENABLED", "GPU_VM_CREATION_ENABLED", "GPU_SHARED_ALLOCATOR"},
	"accelerators.gpu-node-modes":         {"GPU_NODE_MODES"},
	"accelerators.gpu-profiles":           {"GPU_PROFILES"},
	"accelerators.hami-enabled":           {"HAMI_ENABLED"},
	"accelerators.hami-version":           {"HAMI_VERSION"},
	"accelerators.hami-scheduler-version": {"HAMI_KUBE_SCHEDULER_VERSION"},
}

// hostKeys are the settings keys of host data, which hosts.list and
// hosts.set serve: the primary's node name, SSH target and pin, the other
// hosts' SSH targets and pins, the interface overrides, and the storage
// disks per host.
var hostKeys = []string{clusterinit.KeyPrimaryNode, clusterinit.KeySSHHost, clusterinit.KeySSHHostKeySHA256,
	clusterinit.KeyNodeSSHHosts, clusterinit.KeyNodeSSHHostKeys, clusterinit.KeyNodeNICs, clusterinit.KeyCephDevices}

var cephSlotKey = regexp.MustCompile(`^CEPH_NODE_[0-9]+(_DEVICE)?$`)

// preserved lists the keys of file the form has no field or host for, in
// the file's order.
func preserved(st *formspec.State, file *formspec.SettingsFile) []string {
	known := formKeys(st)
	out := []string{}
	for _, k := range file.Keys() {
		if !known(k) && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// formKeys reports the settings keys a served field or host data reads, and
// the file format's version key.
func formKeys(st *formspec.State) func(string) bool {
	known := map[string]bool{clusterinit.KeySpecVersion: true}
	for _, f := range fields(st) {
		if f.ConfigKey != "" {
			known[f.ConfigKey] = true
		}
		for _, k := range fieldlessKeys[f.ID] {
			known[k] = true
		}
	}
	for _, k := range hostKeys {
		known[k] = true
	}
	// The VM root disk's goldens have no row: they go with the shared-rbd
	// root disk, and the form drops them with any other.
	known[clusterinit.KeyVMGolden], known[clusterinit.KeyVMGoldenBlock] = true, true
	// network.ext-net-node-egress-enabled writes the install-only key; a live
	// cluster-config.env spells it without the prefix.
	known["EXT_NET_NODE_EGRESS_ENABLED"] = true
	// The network pattern drops every public-network override when it
	// switches to the cloud network (SelectNetworkPattern).
	return func(k string) bool {
		return known[k] || cephSlotKey.MatchString(k) || strings.HasPrefix(k, "EXT_PUBLIC_") || strings.HasPrefix(k, "EXT_NET_PUBLIC_")
	}
}
