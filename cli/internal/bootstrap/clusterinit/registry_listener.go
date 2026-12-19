/*
Copyright Kube-DC 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package clusterinit

import (
	"fmt"
	"io"
	"strings"
)

const registryListenerMarker = "# image-accel: registry-depot Gateway listener (do not duplicate)"
const registrySetListenerMarker = "# image-accel: registry-depot platform ListenerSet entry (do not duplicate)"

const registryListenerPatchBody = `      patch: |
        - op: add
          path: /spec/listeners/-
          value:
            name: https-registry
            protocol: HTTPS
            port: 443
            hostname: "${REGISTRY_HOSTNAME:=registry.${DOMAIN}}"
            tls:
              mode: Terminate
              certificateRefs:
                - kind: Secret
                  name: registry-server-tls
                  namespace: kube-dc
            allowedRoutes:
              namespaces:
                from: All`

// ensureRegistryDepotListener adds the listener consumed by
// platform/registry-depot/exposure.yaml to the per-cluster platform Flux
// Kustomization. Keeping it here makes registry-depot genuinely optional:
// clusters without the addon do not carry a listener whose Certificate and
// Secret can never become ready.
func ensureRegistryDepotListener(clusterDir string, listenerSet bool, out io.Writer) error {
	path := gatewayKustomizationPath(clusterDir)
	if err := patchFileLines(path, func(lines []string) ([]string, bool, error) {
		return patchPlatformRegistryListener(lines, listenerSet)
	}); err != nil {
		return fmt.Errorf("image-accel: patch the platform registry listener: %w", err)
	}
	kind, _ := platformListenerTarget(listenerSet)
	fmt.Fprintf(out, "[scaffold] registry-depot listener wired on %s (https-registry)\n", kind)
	return nil
}

// patchPlatformRegistryListener composes with an existing spec.patches list
// instead of assuming it is the last key. This matters when object-storage or
// single-IP-NAT already added their own platform patches earlier in scaffold.
func patchPlatformRegistryListener(lines []string, listenerSet bool) ([]string, bool, error) {
	marker := registryListenerMarker
	if listenerSet {
		marker = registrySetListenerMarker
	}
	for _, line := range lines {
		if strings.TrimSpace(line) == marker {
			return lines, false, nil
		}
	}

	kind, name := platformListenerTarget(listenerSet)
	entry := []string{
		"    " + marker,
		"    - target:",
		"        kind: " + kind,
		"        name: " + name,
		"        namespace: envoy-gateway-system",
	}
	entry = append(entry, strings.Split(registryListenerPatchBody, "\n")...)
	return appendPlatformPatch(lines, entry)
}

func appendPlatformPatch(lines, entry []string) ([]string, bool, error) {
	patches := -1
	for i, line := range lines {
		if line == "  patches:" {
			patches = i
			break
		}
	}

	if patches >= 0 {
		// YAML permits a sequence at the same indentation as its key. Match
		// the existing list indentation, and do not mistake a two-space
		// sequence item for the next spec key.
		insert := len(lines)
		itemIndent := 4
		for i := patches + 1; i < len(lines); i++ {
			trimmed := strings.TrimSpace(lines[i])
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if strings.HasPrefix(lines[i], "  - ") && itemIndent == 4 {
				itemIndent = 2
			}
			if strings.HasPrefix(lines[i], "  ") && !strings.HasPrefix(lines[i], "    ") && !strings.HasPrefix(lines[i], "  - ") {
				insert = i
				break
			}
		}
		if itemIndent == 2 {
			for i := range entry {
				if strings.HasPrefix(entry[i], "  ") {
					entry[i] = entry[i][2:]
				}
			}
		}
		result := make([]string, 0, len(lines)+len(entry))
		result = append(result, lines[:insert]...)
		result = append(result, entry...)
		result = append(result, lines[insert:]...)
		return result, true, nil
	}

	// The add-cluster-generated Flux Kustomization has spec as its final
	// root key. Append a new spec.patches list after its last real line.
	end := len(lines)
	for end > 0 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	result := make([]string, 0, end+len(entry)+2)
	result = append(result, lines[:end]...)
	result = append(result, "  patches:")
	result = append(result, entry...)
	result = append(result, "")
	return result, true, nil
}
