package formspec

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

const pin = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// sampleState is a complete multi-node draft with invented names.
func sampleState() *State {
	st := InitialState(&clusterinit.InitOptions{})
	st.Name, st.Domain, st.NodeIP, st.Email = "east", "kdc.east.example.test", "203.0.113.10", "ops@example.test"
	st.HostID, st.SSHHost, st.HostKeySHA256 = "server-1", "admin@server-1.example.test", pin
	st.NodeSSHHosts = "server-2=admin@server-2.example.test,server-3=admin@server-3.example.test"
	st.NodeSSHHostKeys = "server-2=" + pin
	st.NodeNICs = "server-2=eno2"
	st.NetInterface, st.NetVLANID, st.KubeOVNMasterNodes = "eno1", "0", "192.0.2.11"
	st.MetalLBVIP, st.MetalLBInterface = "192.0.2.50", "br-ext-cloud"
	st.CephNodes = []string{"server-1=sdb", "server-2=sdb,sdc"}
	return st
}

func TestFieldIDsAreUniqueAndStable(t *testing.T) {
	pattern := regexp.MustCompile(`^[a-z]+\.[a-z0-9]+(-[a-z0-9]+)*(\.[a-z0-9][a-z0-9.-]*)?$`)
	for name, fields := range map[string][]Field{
		"plain":  Fields(sampleState()),
		"guided": GuidedForm(sampleState()),
	} {
		seen := map[string]bool{}
		for _, f := range fields {
			if !pattern.MatchString(f.ID) {
				t.Errorf("%s: malformed id %q", name, f.ID)
			}
			if !strings.HasPrefix(f.ID, SectionID(f.Section)+".") {
				t.Errorf("%s: %s is not in its section %s", name, f.ID, f.Section)
			}
			if seen[f.ID] {
				t.Errorf("%s: duplicate id %s", name, f.ID)
			}
			seen[f.ID] = true
			if f.Get == nil || f.Set == nil {
				t.Errorf("%s: %s cannot be read and written", name, f.ID)
			}
			if (f.Kind == KindSelect || f.Kind == KindRadio) != (len(f.Options) > 0) {
				t.Errorf("%s: %s has kind %d and %d options", name, f.ID, f.Kind, len(f.Options))
			}
		}
	}
}

// The guided form lists the same fields whatever the draft holds, so a
// front end can be told the form's shape once.
func TestGuidedFormShapeDoesNotDependOnTheDraft(t *testing.T) {
	ids := func(st *State) []string {
		var out []string
		for _, f := range GuidedForm(st) {
			out = append(out, f.ID)
		}
		return out
	}
	want := ids(InitialState(&clusterinit.InitOptions{}))
	other := sampleState()
	other.OSMode, other.Preset, other.GPUPlatform, other.Mode = string(clusterinit.RookCephPVC), string(clusterinit.PresetCloudPublicVLAN), "enabled", "adopt"
	other.CephNodes = []string{"a=sdb", "b=sdb", "c=sdb", "d=sdb", "e=sdb"}
	for _, st := range []*State{sampleState(), other, {}} {
		if got := ids(st); !reflect.DeepEqual(got, want) {
			t.Fatalf("the guided form changed shape:\n got %v\nwant %v", got, want)
		}
	}
	for _, f := range GuidedForm(other) {
		if f.Host != "" {
			t.Errorf("per-host row %s in the guided form", f.ID)
		}
	}
}

// Every settings-file key a field names is one the importer knows.
func TestConfigKeysAreSettingsFileKeys(t *testing.T) {
	fields := append(Fields(), GuidedForm(sampleState())...)
	for _, f := range fields {
		if f.ConfigKey == "" {
			continue
		}
		var o clusterinit.InitOptions
		if ignored := clusterinit.ImportMap(&o, map[string]string{clusterinit.KeySpecVersion: clusterinit.InputSpecVersion, f.ConfigKey: ""}, func(string) bool { return false }); len(ignored) > 0 {
			t.Errorf("%s writes %s, which the settings file does not know", f.ID, f.ConfigKey)
		}
	}
}

func TestCloneSharesNothing(t *testing.T) {
	st := sampleState()
	st.ExtraSets = map[string]string{"EXT_NET_MTU": "1500"}
	st.RetainedInputs = map[string]string{"TLS_MODE": "acme"}
	st.ExplicitEmptySets = map[string]bool{"METALLB_INTERFACE": true}
	st.DroppedCredentialRefs = []string{KeyTLSCert}
	before, _ := json.Marshal(st)
	c := st.Clone()
	c.CephNodes[0] = "changed=sdz"
	c.ExtraSets["EXT_NET_MTU"] = "9000"
	c.RetainedInputs["TLS_MODE"] = "byo-wildcard"
	c.ExplicitEmptySets["X"] = true
	c.DroppedCredentialRefs[0] = "X"
	if after, _ := json.Marshal(st); string(after) != string(before) {
		t.Fatal("a change to the clone reached the original")
	}
}

func TestHostTargetsNameEveryAssignedNode(t *testing.T) {
	st := sampleState()
	st.CephMonNodes = "server-1,server-4"
	targets, err := st.HostTargets()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, h := range targets {
		ids = append(ids, h.ID)
	}
	if want := []string{"server-1", "server-2", "server-3", "server-4"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("targets %v, want %v", ids, want)
	}
	two := targets[1]
	if two.Primary || two.Role != "agent" || two.SSHAlias != "admin@server-2.example.test" || two.HostKeySHA256 != pin || two.NIC != "eno2" || two.Disk != "/dev/sdb" {
		t.Fatalf("server-2: %+v", two)
	}
	if one := targets[0]; !one.Primary || one.Role != "server" || one.NIC != "eno1" {
		t.Fatalf("server-1: %+v", one)
	}
}

func TestDeclaredHostsRoundTripChangesNothing(t *testing.T) {
	st := sampleState()
	st.IngressNodes = "server-2,edge-1"
	hosts := st.DeclaredHosts()
	var ids []string
	for _, h := range hosts {
		ids = append(ids, h.ID)
	}
	if want := []string{"server-1", "server-2", "server-3"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("hosts %v, want %v", ids, want)
	}
	if h := hosts[1]; h.Primary || h.Role() != RoleAgent || h.Disk != "sdb,sdc" || h.NIC != "eno2" || !h.Ingress || h.HostKeySHA256 != pin {
		t.Fatalf("server-2: %+v", h)
	}
	if h := hosts[0]; !h.Primary || h.SSHTarget != "admin@server-1.example.test" || h.HostKeySHA256 != pin || h.Disk != "sdb" || h.NIC != "" {
		t.Fatalf("server-1: %+v", h)
	}
	before, _ := json.Marshal(st)
	if err := st.SetDeclaredHosts(hosts); err != nil {
		t.Fatal(err)
	}
	if after, _ := json.Marshal(st); string(after) != string(before) {
		t.Fatalf("declaring the same hosts changed the form:\n%s\n%s", before, after)
	}
}

func TestSetDeclaredHostsKeepsPinsOnlyForUnchangedTargets(t *testing.T) {
	st := sampleState()
	hosts := st.DeclaredHosts()
	hosts[0].SSHTarget, hosts[0].HostKeySHA256 = "admin@moved.example.test", ""
	hosts[1].HostKeySHA256 = ""
	hosts = append(hosts, Host{ID: "server-4", SSHTarget: "admin@server-4.example.test", Disk: "sdd"})
	if err := st.SetDeclaredHosts(hosts); err != nil {
		t.Fatal(err)
	}
	if st.HostKeySHA256 != "" || st.SSHHost != "admin@moved.example.test" {
		t.Fatalf("the primary kept its pin for a new target: %q", st.HostKeySHA256)
	}
	if st.NodeSSHHostKeys != "server-2="+pin {
		t.Fatalf("an unchanged host lost its pin: %q", st.NodeSSHHostKeys)
	}
	if !strings.Contains(st.NodeSSHHosts, "server-4=admin@server-4.example.test") || st.StorageDevices()["server-4"] != "sdd" {
		t.Fatalf("new host not stored: %q %v", st.NodeSSHHosts, st.StorageDevices())
	}
	// A pin is never set by declaring a host.
	hosts = st.DeclaredHosts()
	hosts[3].HostKeySHA256 = pin
	err := st.SetDeclaredHosts(hosts)
	var he *HostError
	if !errors.As(err, &he) || he.Field != "hostKeySHA256" || he.Index != 3 {
		t.Fatalf("a declared pin was accepted: %v", err)
	}
}

func TestSetDeclaredHostsIsAllOrNothing(t *testing.T) {
	for name, edit := range map[string]func([]Host) []Host{
		"two primaries":         func(h []Host) []Host { h[1].Primary = true; return h },
		"agent without a name":  func(h []Host) []Host { return append(h, Host{SSHTarget: "admin@x.example.test"}) },
		"duplicate":             func(h []Host) []Host { return append(h, Host{ID: "server-2"}) },
		"bad node name":         func(h []Host) []Host { h[2].ID = "Server_3"; return h },
		"agent address":         func(h []Host) []Host { h[1].ManagementAddress = "192.0.2.12"; return h },
		"bad address":           func(h []Host) []Host { h[0].ManagementAddress = "not-an-ip"; return h },
		"injected pair":         func(h []Host) []Host { h[1].SSHTarget = "a@b,server-9=c@d"; return h },
		"line break":            func(h []Host) []Host { h[1].Disk = "sdb\nEVIL=1"; return h },
		"bad device":            func(h []Host) []Host { h[1].Disk = "../../etc"; return h },
		"monitor node removed":  func(h []Host) []Host { return h[:1] },
		"nic without a primary": func(h []Host) []Host { h[0].ID, h[0].NIC = "", "eno1"; return h },
		"nothing to hold":       func(h []Host) []Host { return append(h, Host{ID: "server-9", Ingress: true}) },
	} {
		t.Run(name, func(t *testing.T) {
			st := sampleState()
			st.CephMonNodes = "server-1,server-2"
			before, _ := json.Marshal(st)
			hosts := edit(st.DeclaredHosts())
			if err := st.SetDeclaredHosts(hosts); err == nil {
				t.Fatal("accepted")
			}
			if after, _ := json.Marshal(st); string(after) != string(before) {
				t.Fatal("a refused host list changed the form")
			}
		})
	}
}

func TestSetDeclaredHostsLocalAndNoDiskLayouts(t *testing.T) {
	st := sampleState()
	if _, err := st.SelectStorageMode("file-one"); err != nil {
		t.Fatal(err)
	}
	hosts := st.DeclaredHosts()
	if hosts[0].Disk != "loop0" {
		t.Fatalf("evaluation file not on the primary: %+v", hosts[0])
	}
	hosts[0].Disk = ""
	hosts[1].Disk = "sdb"
	if err := st.SetDeclaredHosts(hosts); err != nil || st.OSDNode != "server-2" || st.OSDDevice != "sdb" {
		t.Fatalf("local disk not moved: %v %q %q", err, st.OSDNode, st.OSDDevice)
	}
	hosts = st.DeclaredHosts()
	hosts[0].Disk = "sdc"
	if err := st.SetDeclaredHosts(hosts); err == nil {
		t.Fatal("two local disks accepted")
	}
	if _, err := st.SelectStorageMode("pvc"); err != nil {
		t.Fatal(err)
	}
	hosts = st.DeclaredHosts()
	hosts[0].Disk = "sdb"
	if err := st.SetDeclaredHosts(hosts); err == nil {
		t.Fatal("a disk accepted for provider volumes")
	}
}

func TestLayoutChoicesRefuseOutsideAFreshInstall(t *testing.T) {
	st := sampleState()
	st.Mode = "adopt"
	before, _ := json.Marshal(st)
	if _, err := st.SelectNetworkPattern(string(clusterinit.PresetCustom)); !errors.Is(err, ErrNetworkNeedsMigration) {
		t.Fatalf("network: %v", err)
	}
	if _, err := st.SelectStorageMode("pvc"); !errors.Is(err, ErrStorageNeedsMigration) {
		t.Fatalf("storage: %v", err)
	}
	if after, _ := json.Marshal(st); string(after) != string(before) {
		t.Fatal("a refused choice changed the form")
	}
}

func TestProblemsNameTheirField(t *testing.T) {
	st := InitialState(&clusterinit.InitOptions{})
	st.Preset = string(clusterinit.PresetCloudPublicVLAN)
	problems := Problems(st, Fields(st))
	byField := map[string]string{}
	for _, p := range problems {
		byField[p.Field] = p.String()
	}
	if got := byField["basics.name"]; got != "Basics/Cluster name: required" {
		t.Errorf("basics.name: %q", got)
	}
	if got := byField["network.preset"]; !strings.HasPrefix(got, "Network: ") {
		t.Errorf("preset requirement: %q", got)
	}
	if got := strings.Join(ValidationErrors(st, Fields(st)), "\n"); !strings.Contains(got, "Basics/Domain: required") {
		t.Errorf("validation errors: %s", got)
	}
}

// Review round 1: every per-node assignment of a host that is no longer
// declared goes with it, also one no disk or interface map shows, and an
// emptied host list lists nothing.
func TestSetDeclaredHostsDropsTheAssignmentsOfRemovedHosts(t *testing.T) {
	without := func(hosts []Host, id string) []Host {
		var out []Host
		for _, h := range hosts {
			if h.ID != id {
				out = append(out, h)
			}
		}
		return out
	}
	t.Run("local OSD without a device", func(t *testing.T) {
		st := sampleState()
		if _, err := st.SelectStorageMode("file-one"); err != nil {
			t.Fatal(err)
		}
		st.OSDDevice = ""
		if err := st.SetDeclaredHosts(nil); err != nil {
			t.Fatal(err)
		}
		if st.OSDNode != "" || len(st.DeclaredHosts()) != 0 {
			t.Fatalf("OSD node %q, hosts %+v", st.OSDNode, st.DeclaredHosts())
		}
	})
	t.Run("entries without a value list no host and go with the next host list", func(t *testing.T) {
		st := sampleState()
		st.NodeNICs = "server-2=eno2,server-4="
		st.CephNodes = append(st.CephNodes, "server-5=")
		for _, h := range st.DeclaredHosts() {
			if h.ID == "server-4" || h.ID == "server-5" {
				t.Fatalf("an entry without a value lists %s", h.ID)
			}
		}
		hosts := st.DeclaredHosts()
		if err := st.SetDeclaredHosts(hosts); err != nil {
			t.Fatal(err)
		}
		if st.NodeNICs != "server-2=eno2" || strings.Contains(strings.Join(st.CephNodes, ","), "server-5") {
			t.Fatalf("entries of undeclared nodes left: %q %v", st.NodeNICs, st.CephNodes)
		}
		if got := st.DeclaredHosts(); !reflect.DeepEqual(got, hosts) {
			t.Fatalf("the list changed:\n%+v\n%+v", hosts, got)
		}
	})
	t.Run("interface override", func(t *testing.T) {
		st := sampleState()
		st.NodeNICs = "server-2=eno2,server-4="
		if err := st.SetDeclaredHosts(without(without(st.DeclaredHosts(), "server-2"), "server-4")); err != nil {
			t.Fatal(err)
		}
		if st.NodeNICs != "" {
			t.Fatalf("removed hosts keep interface overrides: %q", st.NodeNICs)
		}
	})
	t.Run("ingress", func(t *testing.T) {
		st := sampleState()
		st.IngressNodes = "server-2,edge-1"
		if err := st.SetDeclaredHosts(without(st.DeclaredHosts(), "server-2")); err != nil {
			t.Fatal(err)
		}
		if st.IngressNodes != "edge-1" {
			t.Fatalf("ingress nodes %q, want the undeclared edge-1 only", st.IngressNodes)
		}
	})
	t.Run("monitor node is refused, not dropped", func(t *testing.T) {
		st := sampleState()
		st.CephMonNodes = "server-3"
		if err := st.SetDeclaredHosts(without(st.DeclaredHosts(), "server-3")); err == nil || st.CephMonNodes != "server-3" {
			t.Fatalf("removing a monitor host: %v, monitors %q", err, st.CephMonNodes)
		}
	})
	t.Run("everything", func(t *testing.T) {
		st := sampleState()
		st.IngressNodes = "server-2"
		st.CephNodes = append(st.CephNodes, "server-3=")
		if err := st.SetDeclaredHosts([]Host{}); err != nil {
			t.Fatal(err)
		}
		if hosts := st.DeclaredHosts(); len(hosts) != 0 {
			t.Fatalf("an emptied host list lists %+v", hosts)
		}
		if st.HostID != "" || st.SSHHost != "" || st.HostKeySHA256 != "" || st.NodeSSHHosts != "" || st.NodeSSHHostKeys != "" ||
			st.NodeNICs != "" || len(st.CephNodes) != 0 || st.IngressNodes != "" {
			t.Fatalf("host data left behind: %+v", st)
		}
	})
}

// Review round 1: no text field may hold a control character, which the
// settings file refuses; the error is the field's own.
func TestControlCharactersAreAFieldError(t *testing.T) {
	var repo Field
	for _, f := range GuidedForm(sampleState()) {
		if f.ID == "fleet.repo" {
			repo = f
		}
	}
	for _, value := range []string{"/tmp/a\tb", "/tmp/a\nb", "/tmp/a\x07b", "/tmp/a\u0085b", "/tmp/a\x00b"} {
		st := sampleState()
		if err := repo.Set(st, value); err != nil {
			t.Fatal(err)
		}
		if got := FieldError(repo, st); got != ErrControlCharacter.Error() {
			t.Errorf("%q: field error %q", value, got)
		}
		o := &clusterinit.InitOptions{}
		if err := st.Apply(o); err != nil {
			t.Fatal(err)
		}
		if clusterinit.ValidateInputSpec(clusterinit.ExportMap(o)) == nil {
			t.Errorf("%q: the settings file accepts it, so the rule is not the file's", value)
		}
	}
	st := sampleState()
	_ = repo.Set(st, "/tmp/a b")
	if got := FieldError(repo, st); got != "" {
		t.Errorf("a space is refused: %q", got)
	}
}

func TestExternalPreparedStorageFormRoundTrip(t *testing.T) {
	st := sampleState()
	st.OSMode = string(clusterinit.RookDisabled)
	st.DisabledConsent = true
	st.VMStorageMode = string(clusterinit.VMStorageSharedRBDLiveMigration)
	st.ExtraSets = map[string]string{
		"VM_PREPARED_STORAGE_CLASS": "fc-storage", "VM_PREPARED_SNAPSHOT_CLASS": "fc-retain",
		"VM_PREPARED_CSI_DRIVER": "fc.csi.example.test", "VM_PREPARED_FLUX_DEPENDENCY": "site-fc",
	}
	o := clusterinit.InitDefaults()
	if err := st.Apply(o); err != nil {
		t.Fatal(err)
	}
	if !st.preparedVMStorageAvailable() || o.VMStorageMode != clusterinit.VMStorageSharedRBDLiveMigration {
		t.Fatal("external storage mode lost in the install form")
	}
}
