//go:build unix

package draft

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// guard bounds a wait that must not hang. It is a guard, not a measurement.
const guard = 20 * time.Second

func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(guard):
		t.Fatalf("%s did not answer", what)
	}
}

// Review round 2: a CA bundle path that names a FIFO with no writer is a
// field error, and is never opened: the request and the next ones answer.
func TestAFIFOIsAFieldErrorAndNeverRead(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "ca.pem")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	c := open(t, Backend{})
	c.set(validChanges...)
	var st protocol.SpecState
	within(t, "spec.set of a FIFO", func() { st = c.set(protocol.FieldChange{ID: "certificates.trusted-ca-bundle", Value: fifo}) })
	if f := fieldOf(st, "certificates.trusted-ca-bundle"); st.Valid || f.Error == "" {
		t.Fatalf("a FIFO was accepted: valid=%v %+v", st.Valid, f)
	}
	within(t, "spec.get after it", func() { st = c.get() })
	within(t, "hosts.list after it", func() { _, _ = c.s.HostsList(context.Background(), protocol.HostsListParams{}) })
}

// The material is read outside the session's lock: while one request is
// stuck reading it, the others answer.
func TestAStuckMaterialReadHoldsUpOnlyItsOwnRequest(t *testing.T) {
	release := make(chan struct{})
	stuck := make(chan struct{}, 1)
	blocking := false
	c := open(t, Backend{Getenv: func(k string) string {
		if k == clusterinit.KubeDCDNS01SecretKeyEnv && blocking {
			select {
			case stuck <- struct{}{}:
			default:
			}
			<-release
		}
		return "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	}})
	c.set(validChanges...)
	c.set(protocol.FieldChange{ID: "certificates.tls-mode", Value: clusterinit.TLSModeACMEDNS01Route53},
		protocol.FieldChange{ID: "certificates.dns01-route53-zone-id", Value: "Z0123456789ABCDEFGHIJ"},
		protocol.FieldChange{ID: "certificates.dns01-route53-access-key-id", Value: "AKIAEXAMPLEEXAMPLE12"})
	blocking = true
	go func() { _, _ = c.s.SpecGet(context.Background(), protocol.SpecGetParams{}) }()
	select {
	case <-stuck:
	case <-time.After(guard):
		t.Fatal("the material was not read")
	}
	within(t, "hosts.list while a read is stuck", func() { _, _ = c.s.HostsList(context.Background(), protocol.HostsListParams{}) })
	within(t, "hosts.set while a read is stuck", func() {
		list, _ := c.s.HostsList(context.Background(), protocol.HostsListParams{})
		if _, err := c.s.HostsSet(context.Background(), protocol.HostsSetParams{Revision: list.Revision, Hosts: []protocol.Host{}}); err != nil {
			t.Error(err)
		}
	})
	close(release)
}
