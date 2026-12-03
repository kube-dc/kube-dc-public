package clusterinit

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const projectCIDREndpointMarker = "# Project CIDR platform endpoint reservations"

// writeProjectCIDREndpointReservations prevents the fresh site's automatic
// Project networks from taking a block containing a platform endpoint.
// Exact addresses suffice to exclude a containing block without assuming a LAN prefix.
func writeProjectCIDREndpointReservations(clusterDir string, mode Mode, publicIP, arrivingIP string) error {
	if mode != ModeInstall {
		return nil
	}
	envData, err := os.ReadFile(filepath.Join(clusterDir, "cluster-config.env"))
	if err != nil {
		return err
	}
	env := string(envData)
	addresses := []string{publicIP, arrivingIP}
	for _, key := range []string{
		"NODE_EXTERNAL_IP", "METALLB_FLOATING_IP", "KUBE_API_ARRIVAL_IP",
		"ENVOY_GATEWAY_INTERNAL_VIP", "KUBE_API_INTERNAL_VIP", KeyPlatformIngressVIP,
	} {
		addresses = append(addresses, envValue(env, key))
	}
	var reservations []string
	seen := make(map[string]bool, len(addresses))
	for _, addr := range addresses {
		if addr = canonicalIPv4(addr); addr != "" && !seen[addr] {
			seen[addr] = true
			reservations = append(reservations, addr+"/32")
		}
	}
	if len(reservations) == 0 {
		return nil
	}
	sort.Strings(reservations)
	entry := `    ` + projectCIDREndpointMarker + `
    - target:
        kind: HelmRelease
        name: kube-dc
        namespace: kube-dc
      patch: |
        apiVersion: helm.toolkit.fluxcd.io/v2
        kind: HelmRelease
        metadata:
          name: kube-dc
          namespace: kube-dc
        spec:
          values:
            backend:
              projectCidr:
                reservedPlatformEndpoints:
                  - ` + strings.Join(reservations, "\n                  - ")
	return patchFileLines(filepath.Join(clusterDir, "platform.yaml"), func(lines []string) ([]string, bool, error) {
		var hasPatches bool
		for _, line := range lines {
			switch strings.TrimSpace(line) {
			case projectCIDREndpointMarker:
				return lines, false, nil
			case "patches:":
				hasPatches = true
			}
		}
		block := "  patches:\n" + entry
		if hasPatches {
			if !patchesListIsLastSpecKey(lines) {
				return nil, false, fmt.Errorf("expected spec.patches at the end of the generated platform Kustomization")
			}
			block = alignPatchEntries(lines, entry)
		}
		end := len(lines)
		for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		return append(lines[:end], block, ""), true, nil
	})
}
