package setupdemo

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/setup"
)

var fixedTime = time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

// review runs Check with a coordinator of its own, as two separate runs of
// the demo would.
func review(t *testing.T, scenario string) []byte {
	t.Helper()
	c, err := NewCoordinatorWithClock(func() time.Time { return fixedTime })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	st := formspec.InitialState(InitialOptions())
	SeedHosts(st)
	o, host := applied(t, st)
	r, err := c.Check(context.Background(), o, host, scenario)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), c.dir) {
		t.Fatalf("the review names the fixture directory %s: %s", c.dir, body)
	}
	return body
}

func applied(t *testing.T, st *formspec.State) (*clusterinit.InitOptions, setup.Host) {
	t.Helper()
	o := new(clusterinit.InitOptions)
	if err := st.Apply(o); err != nil {
		t.Fatal(err)
	}
	tg := st.HostTarget(st.HostID)
	return o, setup.Host{ID: tg.ID, SSHAlias: tg.SSHAlias, Role: tg.Role, Primary: tg.Primary, HostKeySHA256: tg.HostKeySHA256, ManagementAddress: tg.ManagementAddress, NIC: tg.NIC, Disk: tg.Disk}
}

// A review depends on its inputs and the clock only: not on the temporary
// directory of the run, so a plan hash can be recorded.
func TestCheckIsTheSameInEveryRun(t *testing.T) {
	for _, scenario := range Scenarios {
		t.Run(scenario, func(t *testing.T) {
			first, second := review(t, scenario), review(t, scenario)
			if string(first) != string(second) {
				t.Fatalf("two runs differ:\n%s\n%s", first, second)
			}
		})
	}
}

// The clock decides whether an observation is fresh, so a fixed clock keeps a
// review that passes passing.
func TestCheckJudgesAgeByItsOwnClock(t *testing.T) {
	var r Review
	if err := json.Unmarshal(review(t, "success"), &r); err != nil {
		t.Fatal(err)
	}
	if !r.CanRun || r.Readiness.BlockedCount != 0 {
		t.Fatalf("a review on a fixed clock long past does not pass: %+v", r.Readiness)
	}
}
