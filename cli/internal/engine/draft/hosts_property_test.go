package draft

import (
	"context"
	"errors"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

const testPin = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func toProtocol(hosts []formspec.Host) []protocol.Host {
	out := []protocol.Host{}
	for _, h := range hosts {
		out = append(out, protocol.Host{ID: h.ID, SSHTarget: h.SSHTarget, Role: protocol.HostRole(h.Role()), Primary: h.Primary,
			ManagementAddress: h.ManagementAddress, NIC: h.NIC, Disk: h.Disk, Ingress: h.Ingress, HostKeySHA256: h.HostKeySHA256})
	}
	return out
}

// Review round 2: an accepted hosts.set(L) is followed by hosts.list() == L,
// after the documented normalisation (formspec.NormalizedHosts: primary
// first, hosts with an SSH target in the order sent, the others by name, an
// empty pin showing the pin kept for an unchanged host). A list the form
// cannot hold exactly is refused whole, and nothing changes.
//
// DT2.10: and the pin the session held for an SSH target comes back when a
// host is declared at that target again, so an empty pin shows that pin
// too; naming it is accepted.
func TestHostsSetThenListReturnsTheListSent(t *testing.T) {
	r := rand.New(rand.NewPCG(2026, 1121))
	pick := func(options ...string) string { return options[r.IntN(len(options))] }
	accepted, refused := 0, 0
	for _, layout := range []string{"raw", "file-one", "pvc"} {
		for _, monitors := range []string{"", "server-2"} {
			c := open(t, Backend{Initial: func() *formspec.State {
				st := formspec.InitialState(&clusterinit.InitOptions{})
				st.HostID, st.SSHHost, st.HostKeySHA256 = "server-1", "admin@server-1.example.test", testPin
				st.NodeSSHHosts, st.NodeSSHHostKeys = "server-2=admin@server-2.example.test", "server-2="+testPin
				return st
			}})
			c.set(protocol.FieldChange{ID: "storage.layout", Value: layout})
			if monitors != "" && layout == "raw" {
				c.set(protocol.FieldChange{ID: "storage.ceph-mon-nodes", Value: monitors})
			}
			// The pins the session has held, by endpoint; the first pin of
			// an endpoint is the one kept.
			remembered := map[string]string{}
			record := func(hosts []protocol.Host) {
				for _, h := range hosts {
					if e := endpoint(h.SSHTarget); h.HostKeySHA256 != "" && h.SSHTarget != "" && remembered[e] == "" {
						remembered[e] = h.HostKeySHA256
					}
				}
			}
			for range 300 {
				before, _ := c.s.HostsList(context.Background(), protocol.HostsListParams{})
				record(before.Hosts)
				var list []protocol.Host
				used := map[string]bool{}
				for i := range r.IntN(5) {
					id := pick("server-1", "server-2", "server-3", "server-4", "server-5", "", "Bad_Name")
					if used[id] && r.IntN(4) > 0 {
						continue
					}
					used[id] = true
					h := protocol.Host{ID: id, Role: protocol.RoleAgent,
						SSHTarget: pick("", "", "admin@"+id+".example.test", "admin@other.example.test", "root@"+id+".example.test"),
						NIC:       pick("", "", "eno1", "eno2"),
						Disk:      pick("", "", "", "sdb", "sdb,sdc", "/dev/sdd", "loop0"),
						Ingress:   r.IntN(3) == 0}
					if i == 0 && r.IntN(3) > 0 {
						h.Primary, h.Role = true, protocol.RoleServer
						h.ManagementAddress = pick("", "192.0.2.10")
					}
					if r.IntN(4) == 0 {
						h.HostKeySHA256 = remembered[endpoint(h.SSHTarget)]
					}
					list = append(list, h)
				}
				got, err := c.s.HostsSet(context.Background(), protocol.HostsSetParams{Revision: before.Revision, Hosts: list})
				after, _ := c.s.HostsList(context.Background(), protocol.HostsListParams{})
				if err != nil {
					refused++
					var pe *protocol.Error
					if !errors.As(err, &pe) || pe.Code != protocol.CodeInvalidParams || pe.Data == nil || pe.Data.Reason == "" {
						t.Fatalf("a refusal that is not invalidParams with a reason: %v", err)
					}
					if after.Revision != before.Revision || !reflect.DeepEqual(after.Hosts, before.Hosts) {
						t.Fatalf("a refused list changed the hosts: %v\nlist %+v", err, list)
					}
					continue
				}
				accepted++
				kept := map[string]string{}
				for _, sent := range list {
					for _, h := range before.Hosts {
						if sent.ID == h.ID && sent.SSHTarget == h.SSHTarget {
							kept[h.ID] = h.HostKeySHA256
						}
					}
					if kept[sent.ID] == "" && sent.SSHTarget != "" {
						if pin := remembered[endpoint(sent.SSHTarget)]; pin != "" {
							kept[sent.ID] = pin
						}
					}
				}
				var sent []formspec.Host
				for _, h := range list {
					sent = append(sent, formspec.Host{ID: h.ID, SSHTarget: h.SSHTarget, Primary: h.Primary, ManagementAddress: h.ManagementAddress,
						NIC: h.NIC, Disk: h.Disk, Ingress: h.Ingress})
				}
				want := toProtocol(formspec.NormalizedHosts(sent, kept))
				if !reflect.DeepEqual(got.Hosts, want) || !reflect.DeepEqual(after.Hosts, want) {
					t.Fatalf("layout %s: hosts.set(%+v)\nanswered %+v\nlisted   %+v\nwant     %+v", layout, list, got.Hosts, after.Hosts, want)
				}
			}
		}
	}
	if accepted < 100 || refused < 100 {
		t.Fatalf("the generator is lopsided: %d accepted, %d refused", accepted, refused)
	}
}

// Review round 2, the reported case: an agent kept in the list with its
// only setting cleared is refused, naming the host, instead of vanishing.
func TestHostsSetRefusesAHostItWouldDrop(t *testing.T) {
	c := open(t, Backend{})
	st, err := c.s.HostsSet(context.Background(), protocol.HostsSetParams{Revision: 1, Hosts: []protocol.Host{
		{ID: "a", SSHTarget: "admin@a.example.test", Role: protocol.RoleAgent}}})
	if err != nil || len(st.Hosts) != 1 {
		t.Fatalf("%v %+v", err, st)
	}
	_, err = c.s.HostsSet(context.Background(), protocol.HostsSetParams{Revision: st.Revision, Hosts: []protocol.Host{{ID: "a", Role: protocol.RoleAgent}}})
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeInvalidParams || pe.Data.Field != "hosts[0].sshTarget" || !contains(pe.Message, `"a"`) {
		t.Fatalf("clearing the last setting of a host: %v", err)
	}
	if list, _ := c.s.HostsList(context.Background(), protocol.HostsListParams{}); len(list.Hosts) != 1 || list.Hosts[0].SSHTarget != "admin@a.example.test" {
		t.Fatalf("the refused list changed the hosts: %+v", list)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
