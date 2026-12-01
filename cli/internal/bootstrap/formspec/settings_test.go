package formspec

import (
	"strings"
	"testing"
)

func home() (string, error) { return "/home/operator", nil }

// ReadSettings opens the form as `bootstrap init --config` does, and
// WriteSettings over the file it read changes nothing for a draft nobody
// edited.
func TestReadSettingsThenWriteSettingsIsTheFile(t *testing.T) {
	file := "# a\nCLUSTER_NAME=cloud-2\nKUBE_DC_INIT_ALLOW_DNS_NOT_READY=1\nSOME_FUTURE_FEATURE='on'\nKUBE_DC_VERSION=v9.9.9\n"
	st, f, err := ReadSettings(file, home)
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "cloud-2" || !st.AllowDNSNotReady || st.Repo != "/home/operator/.kube-dc/fleet" {
		t.Fatalf("state %+v", st)
	}
	if strings.Join(f.Ignored, ",") != "KUBE_DC_VERSION" || f.Restore() {
		t.Fatalf("ignored %v, restore %v", f.Ignored, f.Restore())
	}
	w, err := f.WriteSettings(st, home, nil)
	if err != nil || w.Content != file || len(w.Dropped) != 0 || w.SavedSpec {
		t.Fatalf("write %+v %v", w, err)
	}
}

// UnpinHostKeys takes out the pins keep refuses and leaves the rest of the
// host data as it was.
func TestUnpinHostKeys(t *testing.T) {
	st := &State{HostID: "node-1", SSHHost: "admin@node-1.example.test", HostKeySHA256: "SHA256:p",
		RetainedInputs: map[string]string{"KUBE_DC_INIT_SSH_HOST_KEY_SHA256": "SHA256:p", "KUBE_DC_INIT_NODE_SSH_HOST_KEYS": "node-2=SHA256:two,node-3=SHA256:three"},
		NodeSSHHosts:   "node-2=admin@node-2.example.test,node-3=admin@node-3.example.test", NodeSSHHostKeys: "node-2=SHA256:two,node-3=SHA256:three,node-4="}
	removed := st.UnpinHostKeys(func(h Host) bool { return h.ID == "node-3" })
	if len(removed) != 2 || !removed[0].Primary || removed[0].HostKeySHA256 != "SHA256:p" ||
		removed[1].ID != "node-2" || removed[1].SSHTarget != "admin@node-2.example.test" || removed[1].HostKeySHA256 != "SHA256:two" {
		t.Fatalf("removed %+v", removed)
	}
	if st.HostKeySHA256 != "" || st.NodeSSHHostKeys != "node-3=SHA256:three,node-4=" || st.SSHHost != "admin@node-1.example.test" {
		t.Fatalf("state %+v", st)
	}
	if v, ok := st.RetainedInputs["KUBE_DC_INIT_SSH_HOST_KEY_SHA256"]; ok {
		t.Errorf("the settings snapshot still pins the primary: %q", v)
	}
	if again := st.UnpinHostKeys(func(Host) bool { return true }); len(again) != 0 || st.NodeSSHHostKeys != "node-3=SHA256:three,node-4=" {
		t.Fatalf("keeping all changed the state: %+v %+v", again, st)
	}
}
