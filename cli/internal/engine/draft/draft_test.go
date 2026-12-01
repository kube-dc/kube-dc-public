package draft

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// Requests run at the same time. Each spec.set that names the current
// revision either applies whole or is refused as stale, so the revisions of
// the accepted ones are distinct and the last one is what spec.get shows.
func TestConcurrentChangesApplyWholeOrNotAtAll(t *testing.T) {
	b, err := Backend{}.Open(context.Background(), nil, protocol.ClientInfo{})
	if err != nil {
		t.Fatal(err)
	}
	s := b.(*Session)
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := map[int64]string{}
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := context.Background()
			for {
				st, err := s.SpecGet(ctx, protocol.SpecGetParams{})
				if err != nil {
					t.Error(err)
					return
				}
				name := fmt.Sprintf("cluster-%d", i)
				next, err := s.SpecSet(ctx, protocol.SpecSetParams{Revision: st.Revision, Changes: []protocol.FieldChange{
					{ID: "basics.name", Value: name}, {ID: "basics.domain", Value: name + ".example.test"}}})
				var pe *protocol.Error
				if errors.As(err, &pe) && pe.Code == protocol.CodeStale {
					continue
				}
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				if _, dup := accepted[next.Revision]; dup {
					t.Errorf("revision %d accepted twice", next.Revision)
				}
				accepted[next.Revision] = name
				mu.Unlock()
				_, _ = s.HostsList(ctx, protocol.HostsListParams{})
				return
			}
		}()
	}
	wg.Wait()
	st, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
	if st.Revision != 33 || len(accepted) != 32 {
		t.Fatalf("revision %d after %d accepted changes", st.Revision, len(accepted))
	}
	draft, _ := s.Draft()
	if want := accepted[st.Revision]; draft.Name != want || draft.Domain != want+".example.test" {
		t.Fatalf("the draft holds %q / %q, the last accepted change was %q", draft.Name, draft.Domain, want)
	}
}

// Draft hands out a copy: a change to it does not reach the session.
func TestDraftIsACopy(t *testing.T) {
	b, _ := Backend{}.Open(context.Background(), nil, protocol.ClientInfo{})
	s := b.(*Session)
	d, rev := s.Draft()
	d.Name = "changed"
	d.CephNodes = append(d.CephNodes, "x=sdb")
	if again, _ := s.Draft(); again.Name != "" || len(again.CephNodes) != 0 || rev != 1 {
		t.Fatal("the session's draft changed through a copy")
	}
}
