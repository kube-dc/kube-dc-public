package draft

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// initPlanHash is the input hash of the plan `bootstrap init` builds from
// the draft, step by step as init runs them: its flag defaults (pinned to
// init's flags by TestInitFlagDefaultsAreInitDefaults in cmd/kube-dc), the
// form's options, the default fleet path, init's validation (which
// normalises), the input material, then BuildPlan.
func initPlanHash(t *testing.T, c *draftClient, getenv clusterinit.Getenv) string {
	t.Helper()
	d, _ := c.s.Draft()
	o := clusterinit.InitDefaults()
	if err := d.Apply(o); err != nil {
		t.Fatal(err)
	}
	clusterinit.DefaultFleetRepo(o, os.UserHomeDir)
	if err := o.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := clusterinit.BindInputMaterial(o, getenv, nil); err != nil {
		t.Fatal(err)
	}
	plan, err := clusterinit.BuildPlan(o, clusterinit.FleetState{})
	if err != nil {
		t.Fatal(err)
	}
	return "sha256:" + plan.InputHash
}

// unvalidatedHash is what the draft reported before review round 2: the
// options as the form compiles them, not as init plans them.
func unvalidatedHash(t *testing.T, c *draftClient, getenv clusterinit.Getenv) string {
	t.Helper()
	d, _ := c.s.Draft()
	o := clusterinit.InitDefaults()
	clusterinit.DefaultFleetRepo(o, os.UserHomeDir)
	if err := d.Apply(o); err != nil {
		t.Fatal(err)
	}
	if err := clusterinit.BindInputMaterial(o, getenv, nil); err != nil {
		t.Fatal(err)
	}
	h, _ := clusterinit.ComputeInputHash(o)
	return "sha256:" + h
}

// Review round 2: the draft's inputHash is the plan's, for drafts that go
// through every normalisation found between the form and the plan's hash:
// init's validation strips /dev/ from the local OSD device (the reported
// case); device lists with /dev/ and out of order; binding the material
// lower-cases a Cloudflare zone and drops its trailing dot, and fills the
// default Route53 region. Host names, the domain and case elsewhere are
// refused by validation rather than normalised.
func TestInputHashIsThePlansAfterInitNormalises(t *testing.T) {
	token := "abcdefghijklmnopqrstuvwxyz0123456789ABCD"
	secret := "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	getenv := func(k string) string {
		switch k {
		case clusterinit.KubeDCDNS01CloudflareTokenEnv:
			return token
		case clusterinit.KubeDCDNS01SecretKeyEnv:
			return secret
		}
		return ""
	}
	primary := protocol.Host{ID: "server-1", SSHTarget: "admin@server-1.example.test", Role: protocol.RoleServer, Primary: true}
	for _, tc := range []struct {
		name       string
		changes    []protocol.FieldChange
		hosts      []protocol.Host
		normalises bool
	}{
		{"local device path", []protocol.FieldChange{{ID: "storage.layout", Value: "file-one"}, {ID: "storage.osd-device", Value: "/dev/sdb"}},
			[]protocol.Host{{ID: "server-1", SSHTarget: "admin@server-1.example.test", Role: protocol.RoleServer, Primary: true, Disk: "/dev/sdb"}}, true},
		{"multi-node device lists", []protocol.FieldChange{{ID: "storage.layout", Value: "raw"}, {ID: "storage.ceph-replication-size", Value: "2"}},
			[]protocol.Host{{ID: "server-1", SSHTarget: "admin@server-1.example.test", Role: protocol.RoleServer, Primary: true, Disk: "/dev/sdc,/dev/sdb"},
				{ID: "server-2", SSHTarget: "admin@server-2.example.test", Role: protocol.RoleAgent, Disk: "/dev/sdb"}},
			// Apply already strips and sorts multi-node devices; the hash
			// must still be the plan's.
			false},
		{"cloudflare zone", []protocol.FieldChange{{ID: "certificates.dns01-cloudflare-zone", Value: "East.Example.Test."}}, []protocol.Host{primary}, false},
		{"route53 default region", []protocol.FieldChange{{ID: "certificates.tls-mode", Value: clusterinit.TLSModeACMEDNS01Route53},
			{ID: "certificates.dns01-route53-zone-id", Value: "Z0123456789ABCDEFGHIJ"},
			{ID: "certificates.dns01-route53-access-key-id", Value: "AKIAEXAMPLEEXAMPLE12"}}, []protocol.Host{primary}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := open(t, Backend{Getenv: getenv})
			c.set(validChanges...)
			hostsSet := func(hosts []protocol.Host) {
				t.Helper()
				list, _ := c.s.HostsList(context.Background(), protocol.HostsListParams{})
				if _, err := c.s.HostsSet(context.Background(), protocol.HostsSetParams{Revision: list.Revision, Hosts: hosts}); err != nil {
					t.Fatal(err)
				}
			}
			hostsSet([]protocol.Host{primary})
			c.set(tc.changes...)
			hostsSet(tc.hosts)
			st := c.get()
			if !st.Valid {
				var errs []string
				for _, f := range st.Fields {
					if f.Error != "" {
						errs = append(errs, f.ID+": "+f.Error)
					}
				}
				t.Fatalf("not valid: %v", errs)
			}
			if want := initPlanHash(t, c, getenv); st.InputHash != want {
				t.Fatalf("inputHash %s, the plan's %s", st.InputHash, want)
			}
			if tc.normalises && unvalidatedHash(t, c, getenv) == st.InputHash {
				t.Fatal("the case does not exercise init's normalisation")
			}
		})
	}
}

// What the form accepts and init refuses before it plans is a field error,
// and the draft is not valid.
func TestInitRefusalsAreFieldErrors(t *testing.T) {
	c := open(t, Backend{})
	c.set(validChanges...)
	// init reports one kind of refusal at a time.
	st := c.set(protocol.FieldChange{ID: "storage.layout", Value: "raw"})
	if f := fieldOf(st, "storage.layout"); st.Valid || st.InputHash != "" || f.Error == "" {
		t.Errorf("a multi-node layout without disks: valid=%v %+v", st.Valid, f)
	}
	st = c.set(protocol.FieldChange{ID: "storage.layout", Value: "pvc"}, protocol.FieldChange{ID: "fleet.owner", Value: ""})
	if f := fieldOf(st, "fleet.owner"); st.Valid || st.InputHash != "" || f.Error == "" {
		t.Errorf("a new repository without an owner: valid=%v %+v", st.Valid, f)
	}
}

// Review round 3: the defaults init fills in before it plans are in the
// draft's hash: init's flag defaults for what the form leaves out
// (image acceleration, the local VM disk), and
// the default fleet path when the fleet path is empty. Each case is checked
// against the plan's hash and against the hash without that default.
func TestInputHashHasInitsDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	c := open(t, Backend{})
	st := c.set(validChanges...)
	if !st.Valid {
		t.Fatal("base draft not valid")
	}
	if want := initPlanHash(t, c, os.Getenv); st.InputHash != want {
		t.Fatalf("inputHash %s, the plan's %s", st.InputHash, want)
	}
	d, _ := c.s.Draft()
	planned, err := d.PlanInput(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".kube-dc", "fleet"); planned.Repo != want {
		t.Fatalf("an empty fleet path plans as %q, init plans %q", planned.Repo, want)
	}
	defaults := clusterinit.InitDefaults()
	if !planned.ImageAcceleration || planned.VMStorageMode != defaults.VMStorageMode {
		t.Fatalf("init's flag defaults are not in the planned options: image acceleration %v, VM disk %q, allocator %q",
			planned.ImageAcceleration, planned.VMStorageMode, planned.GPUSharedAllocator)
	}
	without := func(edit func(*clusterinit.InitOptions)) string {
		o := *planned
		edit(&o)
		plan, err := clusterinit.BuildPlan(&o, clusterinit.FleetState{})
		if err != nil {
			t.Fatal(err)
		}
		return "sha256:" + plan.InputHash
	}
	for name, edit := range map[string]func(*clusterinit.InitOptions){
		"fleet path":         func(o *clusterinit.InitOptions) { o.Repo = "" },
		"image acceleration": func(o *clusterinit.InitOptions) { o.ImageAcceleration = false },
		"VM disk":            func(o *clusterinit.InitOptions) { o.VMStorageMode = "" },
	} {
		if without(edit) == st.InputHash {
			t.Errorf("%s: the default does not reach the hash, so the case tests nothing", name)
		}
	}
	// The draft opens with the default path, as init's form does; cleared,
	// the path is still init's default when the plan is hashed.
	if f := fieldOf(st, "fleet.repo"); f.Value != filepath.Join(home, ".kube-dc", "fleet") {
		t.Fatalf("the draft opens with fleet path %q", f.Value)
	}
	cleared := c.set(protocol.FieldChange{ID: "fleet.repo", Value: ""})
	if fieldOf(cleared, "fleet.repo").Value != "" || cleared.InputHash != st.InputHash {
		t.Fatalf("an empty fleet path: %s, with the default %s", cleared.InputHash, st.InputHash)
	}
	// A fleet path the input names is kept; another home changes nothing.
	t.Setenv("HOME", t.TempDir())
	named := c.set(protocol.FieldChange{ID: "fleet.repo", Value: "/srv/fleet"})
	if want := initPlanHash(t, c, os.Getenv); named.InputHash != want || named.InputHash == st.InputHash {
		t.Fatalf("a named fleet path: %s, the plan's %s", named.InputHash, want)
	}
}
