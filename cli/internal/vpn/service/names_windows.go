package service

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/mgr"
)

// Windows' Name Resolution Policy Table: rules that send the names under some
// domains to a name server of their own. They are registry keys and outlive
// the service and the computer's restart, so ours can be told by their name,
// and the service removes them when it starts.
const (
	localRules  = `SYSTEM\CurrentControlSet\Services\Dnscache\Parameters\DnsPolicyConfig`
	policyRules = `SOFTWARE\Policies\Microsoft\Windows NT\DNSClient\DnsPolicyConfig`
	// rulePrefix and two digits: no other program makes these.
	rulePrefix = "{6b646376-706e-4a1c-9d2e-5f3b0c71a8"
	// Windows ignores a rule with more domains.
	zonesPerRule = 50
	// The rule has name servers, and nothing else.
	genericServers = 0x8
)

type rule struct {
	key     string
	zones   []string // lower case, without the dots around
	servers []netip.Addr
}

func (r rule) ours() bool { return strings.HasPrefix(strings.ToLower(r.key), rulePrefix) }

func ruleKey(i int) string { return fmt.Sprintf("%s%02d}", rulePrefix, i) }

// readRules has the rules of one of the two tables, which often is not there.
func readRules(table string) ([]rule, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, table, registry.ENUMERATE_SUB_KEYS)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer k.Close()
	keys, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	var out []rule
	for _, name := range keys {
		one, err := registry.OpenKey(k, name, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			continue // removed meanwhile
		}
		if err != nil {
			return nil, err
		}
		zones, _, _ := one.GetStringsValue("Name")
		servers, _, _ := one.GetStringValue("GenericDNSServers")
		_ = one.Close()
		out = append(out, newRule(name, zones, servers))
	}
	return out, nil
}

func newRule(key string, zones []string, servers string) rule {
	r := rule{key: key}
	for _, z := range zones {
		r.zones = append(r.zones, strings.ToLower(strings.Trim(z, ".")))
	}
	for _, s := range strings.FieldsFunc(servers, func(c rune) bool { return c == ';' || c == ',' || c == ' ' }) {
		if a, err := netip.ParseAddr(s); err == nil {
			r.servers = append(r.servers, a.Unmap())
		}
	}
	return r
}

func allRules() ([]rule, error) {
	local, err := readRules(localRules)
	if err != nil {
		return nil, err
	}
	policy, err := readRules(policyRules)
	return append(local, policy...), err
}

// usable says why rules made here do not work, if they do not: nil, ErrNoNames
// or ErrNamesTaken.
func usable(zones []string) error {
	// With rules in a policy of the computer's administrator Windows does not
	// look at the others.
	policy, err := readRules(policyRules)
	if err != nil {
		return err
	}
	if len(policy) > 0 {
		return ErrNoNames
	}
	local, err := readRules(localRules)
	if err != nil {
		return err
	}
	if taken(local, zones) {
		return ErrNamesTaken
	}
	return nil
}

// taken says whether another program has a rule for one of the zones or for
// names in it: Windows takes the longest that fits.
func taken(rules []rule, zones []string) bool {
	return slices.ContainsFunc(rules, func(r rule) bool {
		return !r.ours() && slices.ContainsFunc(r.zones, func(z string) bool {
			return slices.ContainsFunc(zones, func(ours string) bool { return z == ours || strings.HasSuffix(z, "."+ours) })
		})
	})
}

// complete says whether our rules send exactly these zones to the server.
func complete(rules []rule, server netip.Addr, zones []string) bool {
	var have []string
	for _, r := range rules {
		if !r.ours() {
			continue
		}
		if len(r.servers) != 1 || r.servers[0] != server {
			return false
		}
		have = append(have, r.zones...)
	}
	return !slices.ContainsFunc(zones, func(z string) bool { return !slices.Contains(have, z) })
}

func setRules(server netip.Addr, zones []string) (bool, error) {
	switch err := usable(zones); {
	case errors.Is(err, ErrNoNames), errors.Is(err, ErrNamesTaken):
		return false, nil
	case err != nil:
		return false, err
	}
	i := 0
	for some := range slices.Chunk(zones, zonesPerRule) {
		if err := writeRule(ruleKey(i), server, some); err != nil {
			return false, fmt.Errorf("write a name rule: %w", err)
		}
		i++
	}
	err := rulesChanged()
	if errors.Is(err, errNoDNSService) {
		// Switched off on this computer: nobody would follow the rules.
		if _, err = removeRules(); errors.Is(err, errNoDNSService) {
			err = nil
		}
		return false, err
	}
	return err == nil, err
}

func writeRule(key string, server netip.Addr, zones []string) error {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, localRules+`\`+key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	under := make([]string, 0, len(zones))
	for _, z := range zones {
		// With the dot: the names under it.
		under = append(under, "."+z)
	}
	return errors.Join(
		k.SetDWordValue("Version", 2),
		k.SetStringValue("Comment", "Kube-DC VPN. Removed when it disconnects."),
		k.SetStringValue("DisplayName", "Kube-DC VPN"),
		k.SetStringValue("GenericDNSServers", server.String()),
		k.SetDWordValue("ConfigOptions", genericServers),
		k.SetStringsValue("Name", under),
	)
}

// removeRules removes our rules, whoever left them, and no others. It says
// whether there were any.
func removeRules() (found bool, err error) {
	rules, err := readRules(localRules)
	if err != nil {
		return false, err
	}
	for _, r := range rules {
		if r.ours() {
			found = true
			if err := registry.DeleteKey(registry.LOCAL_MACHINE, localRules+`\`+r.key); err != nil && !errors.Is(err, registry.ErrNotExist) {
				return true, fmt.Errorf("remove a name rule: %w", err)
			}
		}
	}
	if !found {
		return false, nil
	}
	return true, rulesChanged()
}

var (
	dnsapi          = windows.NewLazySystemDLL("dnsapi.dll")
	procFlushDNS    = dnsapi.NewProc("DnsFlushResolverCache")
	errNoDNSService = errors.New("Windows' name service does not take the change")
)

// rulesChanged makes Windows read the rules, and forget the answers it had.
func rulesChanged() error {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(m)
	h, err := windows.OpenService(m, windows.StringToUTF16Ptr("Dnscache"), windows.SERVICE_PAUSE_CONTINUE)
	if err != nil {
		return fmt.Errorf("%w: %w", errNoDNSService, err)
	}
	s := &mgr.Service{Name: "Dnscache", Handle: h}
	defer s.Close()
	var st windows.SERVICE_STATUS
	if err := windows.ControlService(h, windows.SERVICE_CONTROL_PARAMCHANGE, &st); err != nil {
		return fmt.Errorf("%w: %w", errNoDNSService, err)
	}
	if procFlushDNS.Find() == nil {
		_, _, _ = procFlushDNS.Call()
	}
	return nil
}

// NamesHere says whether programs of this computer ask the tunnel's name
// server for the zones. It needs no rights.
func NamesHere(ctx context.Context, _ string, server netip.Addr, zones []string) error {
	if err := usable(zones); err != nil {
		return err
	}
	rules, err := readRules(localRules)
	if err != nil {
		return err
	}
	if !complete(rules, server, zones) {
		return ErrNamesLost
	}
	// A name nobody has and nobody asked for before: the answer that there is
	// none comes from the gateway, by the way set up above.
	asked := make(chan error, 1)
	go func() { asked <- lookUp(fmt.Sprintf("kube-dc-vpn-check-%08x.%s", rand.Uint32(), zones[0])) }()
	select {
	case err = <-asked:
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err == nil || errors.Is(err, windows.DNS_ERROR_RCODE_NAME_ERROR) || errors.Is(err, windows.DNS_INFO_NO_RECORDS) {
		return nil
	}
	return errors.New("this computer's resolver gets no answer")
}

// lookUp asks Windows for a name as any program does, but only name servers.
func lookUp(name string) error {
	const bypassCache, noHosts, noNetBIOS, noMulticast = 0x8, 0x40, 0x80, 0x800
	var records *windows.DNSRecord
	err := windows.DnsQuery(name, windows.DNS_TYPE_A, bypassCache|noHosts|noNetBIOS|noMulticast, nil, &records, nil)
	if records != nil {
		windows.DnsRecordListFree(records, 1)
	}
	return err
}
