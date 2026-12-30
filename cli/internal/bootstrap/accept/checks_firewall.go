package accept

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Read readiness for the current template. A successful old rollout or a
// DaemonSet reporting zero desired pods is not evidence of enforcement.
func checkHostFirewall(ctx context.Context, o Options) (Check, Check) {
	c := Check{Name: "host/firewall", Required: true, Outcome: Skipped, Detail: "cannot verify node coverage"}
	external := Check{Name: "host/public-ports", Outcome: Skipped, Detail: "no independent observation supplied (--host-port-report)"}
	labels, err := o.K8s.NodeLabels(ctx)
	if err != nil || len(labels) == 0 {
		return c, external
	}
	sets, err := o.K8s.ListResourceObjects(ctx, "apps", "v1", "daemonsets", "kube-system")
	if err != nil {
		return c, external
	}
	ds := namespacedObject(sets, "kube-system", "kube-dc-host-firewall")
	c.Outcome = Fail
	c.Detail = "missing or not enforcing on every node"
	mode := nestedString(ds, "spec", "template", "metadata", "labels", "mode")
	if mode == "observe" {
		c.Detail = "observation or canary in progress"
	}
	generation, _ := nestedInt(ds, "metadata", "generation")
	observed, _ := nestedInt(ds, "status", "observedGeneration")
	misscheduled, _ := nestedInt(ds, "status", "numberMisscheduled")
	covered := mode == "enforce" && generation > 0 && generation == observed && misscheduled == 0
	for _, key := range []string{"desiredNumberScheduled", "numberReady", "numberAvailable", "updatedNumberScheduled"} {
		n, ok := nestedInt(ds, "status", key)
		covered = covered && ok && n == int64(len(labels))
	}
	if covered {
		c.Outcome = Pass
		c.Detail = fmt.Sprintf("enforcing on %d nodes", len(labels))
	}
	if o.HostPortReport != "" {
		external = checkPortReport(ctx, o, ds, len(labels))
	}
	return c, external
}

// HostPortReport is the result of an independent, operator-authorized
// external check. Each address lists all open TCP ports observed there.
type HostPortReport struct {
	ObservedAt time.Time           `json:"observedAt"`
	Source     string              `json:"source"`
	Complete   bool                `json:"complete"`
	OpenTCP    map[string][]uint16 `json:"openTCP"`
}

func checkPortReport(ctx context.Context, o Options, ds map[string]any, count int) Check {
	c := Check{Name: "host/public-ports", Outcome: Skipped, Required: true, Detail: "missing, stale or incomplete external evidence"}
	var report HostPortReport
	data, err := os.ReadFile(o.HostPortReport)
	if err != nil || json.Unmarshal(data, &report) != nil || !report.Complete || time.Since(report.ObservedAt) > 24*time.Hour || time.Since(report.ObservedAt) < 0 {
		return c
	}
	source, err := netip.ParseAddr(report.Source)
	if err != nil || !source.IsGlobalUnicast() || source.Zone() != "" {
		return c
	}
	source = source.Unmap()
	nodes, err := o.K8s.ListResourceObjects(ctx, "", "v1", "nodes", "")
	if err != nil || len(nodes) != count {
		return c
	}
	targets := map[string]bool{}
	for _, node := range nodes {
		for _, item := range nestedSlice(node, "status", "addresses") {
			a, _ := item.(map[string]any)
			if a["type"] != "InternalIP" && a["type"] != "ExternalIP" {
				continue
			}
			ip, err := netip.ParseAddr(nestedString(a, "address"))
			if err != nil {
				return c
			}
			ip = ip.Unmap()
			if ip == source {
				c.Detail = "observation source is a trusted node"
				return c
			}
			if !ip.IsPrivate() && ip.IsGlobalUnicast() {
				targets[ip.String()] = true
			}
		}
	}
	// Include the configured arrival address for a provider's one-to-one
	// mapping even if it is absent from Node.status.addresses.
	external, _ := o.K8s.GetConfigMapData(ctx, "flux-system", "cluster-config", "NODE_EXTERNAL_IP")
	if ip, err := netip.ParseAddr(strings.TrimSpace(external)); err == nil && ip.IsGlobalUnicast() && !ip.IsPrivate() {
		targets[ip.String()] = true
	}
	if len(targets) == 0 {
		c.Detail = "no public node or NAT address available to verify"
		return c
	}
	env := map[string]string{}
	for _, item := range nestedSlice(ds, "spec", "template", "spec", "containers") {
		container, _ := item.(map[string]any)
		if container["name"] != "firewall" {
			continue
		}
		for _, v := range nestedSlice(container, "env") {
			pair, _ := v.(map[string]any)
			if value := strings.TrimPrefix(nestedString(pair, "value"), "kdc-"); value != "none" {
				env[nestedString(pair, "name")] = value
			}
		}
	}
	if env["MODE"] == "" || env["PODS"] == "" || env["JOIN"] == "" {
		return c
	}
	allowed := map[uint16]bool{80: true, 443: true}
	for _, s := range strings.Split(env["TCP"], ",") {
		if s == "" {
			continue
		}
		port, err := strconv.ParseUint(strings.TrimSpace(s), 10, 16)
		if err != nil {
			return c
		}
		allowed[uint16(port)] = true
	}
	for _, key := range []string{"TRUSTED", "PODS", "JOIN", "API", "SSH"} {
		port := map[string]uint16{"API": 6443, "SSH": 22}[key]
		permit := env[key] == ""
		for _, s := range strings.Split(env[key], ",") {
			if s == "" {
				continue
			}
			p, err := netip.ParsePrefix(strings.TrimSpace(s))
			if err != nil {
				return c
			}
			if p.Contains(source) {
				permit = true
			}
		}
		if port != 0 {
			allowed[port] = permit
		} else if env[key] != "" && permit {
			c.Detail = "observation source is in a trusted network"
			return c
		}
	}
	if len(report.OpenTCP) == 0 {
		return c
	}
	var failures []string
	for target, ports := range report.OpenTCP {
		addr, err := netip.ParseAddr(target)
		if err != nil || ports == nil || !addr.IsGlobalUnicast() || addr.IsPrivate() {
			return c
		}
		delete(targets, addr.String())
		for _, port := range ports {
			if !allowed[port] {
				failures = append(failures, fmt.Sprintf("%s TCP %d", target, port))
			}
		}
	}
	if len(failures) > 0 {
		sort.Strings(failures)
		c.Outcome = Fail
		c.Detail = "unexpected open ports on " + strings.Join(failures, ", ")
		return c
	}
	if len(targets) > 0 {
		return c
	}
	c.Outcome = Pass
	c.Detail = fmt.Sprintf("external report covers %d addresses", len(report.OpenTCP))
	return c
}
