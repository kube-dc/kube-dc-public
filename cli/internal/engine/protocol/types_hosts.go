package protocol

import "time"

// HostRole is a server's part in the cluster.
type HostRole string

const (
	// RoleServer: a control-plane node.
	RoleServer HostRole = "server"
	// RoleAgent: a worker node.
	RoleAgent HostRole = "agent"
)

// Host is one target server as the draft declares it.
type Host struct {
	// ID names the host in this draft.
	ID string `json:"id"`
	// SSHTarget is user@host or an alias from the SSH configuration of the
	// machine that opens the connection.
	SSHTarget string `json:"sshTarget"`
	// Role is the host's part in the cluster.
	Role HostRole `json:"role"`
	// Primary marks the first server, which the others join.
	Primary bool `json:"primary,omitempty"`
	// ManagementAddress is the address the other nodes reach this one at.
	ManagementAddress string `json:"managementAddress,omitempty"`
	// NIC is the interface that carries tenant traffic.
	NIC string `json:"nic,omitempty"`
	// Disk is the raw device given to storage, when there is one.
	Disk string `json:"disk,omitempty"`
	// Ingress marks a host that receives traffic from outside.
	Ingress bool `json:"ingress,omitempty"`
	// HostKeySHA256 is the pinned host-key fingerprint. Empty means not yet
	// trusted.
	HostKeySHA256 string `json:"hostKeySHA256,omitempty"`
}

// HostsListParams asks for the declared hosts.
type HostsListParams struct{}

// HostsListResult is the declared hosts.
type HostsListResult struct {
	// Revision is the draft revision the list belongs to.
	Revision int64 `json:"revision"`
	// Hosts are in declaration order.
	Hosts []Host `json:"hosts"`
}

// HostsSetParams replaces the declared hosts. A pin is kept for a host whose
// ID and SSHTarget are unchanged, and given back to a host declared at an
// SSHTarget the session held a pin for; no other pin can be named.
type HostsSetParams struct {
	// Revision is the revision the caller last saw.
	Revision int64 `json:"revision"`
	// Hosts is the new list.
	Hosts []Host `json:"hosts"`
}

// HostsTrustParams pins a host key that a person has confirmed. The engine
// asks with prompt.hostKey when it meets an unknown key itself; this method is
// for a front end that showed the fingerprint first, for example one the
// person read from the server's console. Only a front end that declared
// ClientInfo.Prompts may call it. A host that already has a pinned key keeps
// it: trusting another fails with CodeHostKeyMismatch, and trusting the same
// one changes nothing.
type HostsTrustParams struct {
	// Revision is the draft revision the person was looking at. A different
	// current revision fails with CodeStale.
	Revision int64 `json:"revision"`
	// HostID names the host.
	HostID string `json:"hostId"`
	// SSHTarget is the target the fingerprint was shown for. The pin is
	// refused with CodeStale when the host now has another target.
	SSHTarget string `json:"sshTarget"`
	// FingerprintSHA256 is the fingerprint the person confirmed, in OpenSSH
	// form ("SHA256:" and 43 characters of unpadded base64), and nothing
	// else. A front end that lets a person paste the server's public-key
	// line, as the installer's host-key field does, turns it into its
	// fingerprint first.
	FingerprintSHA256 string `json:"fingerprintSHA256"`
}

// HostKey is the key a host presented.
type HostKey struct {
	// Address is the host and port that was dialed.
	Address string `json:"address"`
	// Algorithm is the key type, for example "ssh-ed25519".
	Algorithm string `json:"algorithm"`
	// FingerprintSHA256 is the key's fingerprint in OpenSSH form.
	FingerprintSHA256 string `json:"fingerprintSHA256"`
}

// NIC is one network interface of a host.
type NIC struct {
	// Name is the interface name.
	Name string `json:"name"`
	// MAC is the hardware address.
	MAC string `json:"mac,omitempty"`
	// MTU is the interface's MTU.
	MTU int `json:"mtu,omitempty"`
	// Addresses are the addresses bound to it.
	Addresses []string `json:"addresses,omitempty"`
	// Prefixes are the networks it is in.
	Prefixes []string `json:"prefixes,omitempty"`
}

// Disk is the device a host would give to storage.
type Disk struct {
	// SelectedPath is the path the draft names.
	SelectedPath string `json:"selectedPath"`
	// ResolvedPath is the device the path resolves to now.
	ResolvedPath string `json:"resolvedPath,omitempty"`
	// StableID identifies the device across reboots and renames. A wipe is
	// confirmed against this, never against a path.
	StableID string `json:"stableId,omitempty"`
	// Serial is the device's serial number.
	Serial string `json:"serial,omitempty"`
	// SizeBytes is the device's size.
	SizeBytes uint64 `json:"sizeBytes,omitempty"`
	// InUse is true when the device has mounts, holders, partitions, a
	// filesystem or other signatures.
	InUse bool `json:"inUse,omitempty"`
}

// HostFacts are read-only observations of a host.
type HostFacts struct {
	// MachineID identifies the installed system.
	MachineID string `json:"machineId,omitempty"`
	// HostKey is the key the host presented.
	HostKey *HostKey `json:"hostKey,omitempty"`
	// OSID is the distribution, as os-release names it.
	OSID string `json:"osId,omitempty"`
	// OSVersion is the distribution version.
	OSVersion string `json:"osVersion,omitempty"`
	// Kernel is the running kernel release.
	Kernel string `json:"kernel,omitempty"`
	// Architecture is the machine architecture.
	Architecture string `json:"architecture,omitempty"`
	// CPUs is the number of logical processors.
	CPUs int `json:"cpus,omitempty"`
	// MemoryKiB is the installed memory.
	MemoryKiB uint64 `json:"memoryKiB,omitempty"`
	// FreeBytes is the free space on the root filesystem.
	FreeBytes uint64 `json:"freeBytes,omitempty"`
	// Virtualization is true when /dev/kvm is usable, so the host can run
	// virtual machines.
	Virtualization bool `json:"virtualization,omitempty"`
	// NICs are the host's network interfaces.
	NICs []NIC `json:"nics,omitempty"`
	// SelectedDisk is the device the draft gives to storage.
	SelectedDisk *Disk `json:"selectedDisk,omitempty"`
}

// HostState summarises what is known about a host.
type HostState string

const (
	// HostUnknown: not inspected yet, or not reachable.
	HostUnknown HostState = "unknown"
	// HostObserved: inspected, nothing blocks.
	HostObserved HostState = "observed"
	// HostBlocked: inspected, and at least one check blocks.
	HostBlocked HostState = "blocked"
)

// HostObservation is the result of inspecting one host.
type HostObservation struct {
	// ID names the host.
	ID string `json:"id"`
	// State summarises the checks.
	State HostState `json:"state"`
	// ObservedAt is when the host was inspected.
	ObservedAt time.Time `json:"observedAt"`
	// Facts are what was read.
	Facts HostFacts `json:"facts"`
	// Checks are the findings for this host.
	Checks []Finding `json:"checks"`
}

// HostsDiscoverParams inspects hosts with read-only commands. Nothing on a host
// changes. Each finding is also sent as a check.result event as it arrives.
type HostsDiscoverParams struct {
	// Invocation is a label the caller chooses for this call. The engine
	// repeats it in every check.result event the call produces and in the
	// result.
	Invocation string `json:"invocation,omitempty"`
	// HostIDs limits the inspection. Empty means every declared host.
	HostIDs []string `json:"hostIds,omitempty"`
}

// HostsDiscoverResult is the inspection of the requested hosts.
type HostsDiscoverResult struct {
	// Revision is the draft revision that was inspected.
	Revision int64 `json:"revision"`
	// Invocation repeats the label of the call that produced the result.
	Invocation string `json:"invocation,omitempty"`
	// Hosts are in declaration order.
	Hosts []HostObservation `json:"hosts"`
}
