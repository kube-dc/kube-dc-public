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

// Image-acceleration scaffolding — the on-cluster image path that keeps VM
// and container pulls off the WAN. Two pieces, both default-on for new
// clusters (a real install without them re-pulls every containerdisk from
// the internet and leaves tenant OS-image imports at upstream mirror speed):
//
//   - cdi-os-mirror    S3 (RGW) mirror of tenant OS images + weekly refresh
//     CronJob, so CDI HTTP-source imports stay on-cluster.
//   - registry-depot   zot: an S3-backed container registry (anonymous read,
//     authenticated push) that the RKE2 embedded registry
//     mirror (spegel, default-on in bootstrap install)
//     P2P-shares across nodes.
//
// tenant-addons USED to be a third piece here. It is not an accelerator — it
// carries the tenant CNI — and gating it behind this flag shipped managed
// clusters with no CNI at all. It now has its own unconditional writer,
// WriteTenantBaseline, below.
//
// The shared manifests ship in the fleet-starter (platform/cdi-os-mirror,
// platform/registry-depot); this writer adds the
// per-cluster Flux Kustomizations and generates the one secret the starter
// cannot carry: registry-depot's push credential (SOPS blobs are excluded
// from the starter, so a fresh fleet must mint its own).
//
// Graceful with older starters: a piece whose platform/ directory is absent
// is skipped with a warning instead of failing the whole scaffold.
package clusterinit

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// ImageAccelSpec selects the image-acceleration pieces. Zero value = off
// (legacy/API callers); the --image-acceleration flag defaults it to true.
type ImageAccelSpec struct {
	Enabled bool
	// S3 reports whether the install scaffolds object storage; the
	// S3-backed pieces (cdi-os-mirror, registry-depot) depend on
	// infra-object-storage and are skipped without it.
	S3 bool
	// Set only for a reviewed fresh scaffold with the platform ListenerSet.
	platformListenerSet bool
}

// imageAccelPieces are the per-piece shared-tree directories (relative to
// the fleet root) and the per-cluster Flux Kustomization each one gets.
var imageAccelPieces = []struct {
	name       string
	platform   string // shared tree that must exist in the starter
	yamlFn     func(cluster string) string
	needSecret bool // registry-depot: mint the push credential
	needsS3    bool // depends on infra-object-storage (skipped when absent)
}{
	// tenant-addons is NOT here on purpose — see WriteTenantBaseline.
	{"cdi-os-mirror", "platform/cdi-os-mirror", cdiOSMirrorYAML, false, true},
	{"registry-depot", "platform/registry-depot", registryDepotYAML, true, true},
}

// WriteTenantBaseline scaffolds `clusters/<name>/tenant-addons.yaml`, the Flux
// Kustomization that carries the managed-cluster BASELINE into tenant clusters
// via Sveltos: Cilium CNI, CoreDNS, and metrics-server.
//
// UNCONDITIONAL, and that is the whole point of this function existing. This
// wiring used to be the first entry in imageAccelPieces, so an install that
// turned image-acceleration off silently got no tenant-addons Kustomization —
// and therefore no CNI. Tenant nodes then come up NotReady with csr-approver
// stuck Pending, which is not recognisable as "the image-acceleration flag was
// off". That has already happened on an on-prem install whose managed
// clusters shipped with no CNI at all — it is not a hypothetical.
//
// A CNI is not an accelerator. Neither is DNS, and neither is the Metrics API
// that `kubectl top` and the worker-autoscaler utilisation trigger both need.
// These are the floor a managed cluster has to stand on, so they are wired for
// every cluster and are not reachable by any feature flag.
//
// NOTE ON PLACEMENT: this stays a SEPARATE Flux Kustomization that dependsOn
// `platform` rather than moving into platform/kustomization.yaml, because its
// contents are Sveltos ClusterProfile CRs. `platform` is dry-run atomically, so
// a ClusterProfile rendered there before platform/sveltos/ has registered its
// CRDs fails "no matches for kind ClusterProfile" and aborts the ENTIRE platform
// apply on a fresh cluster (the CRD-before-CR convention at the top of
// platform/kustomization.yaml, installer-bugs D1).
func WriteTenantBaseline(fleetRepo, clusterName string, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}
	const shared = "platform/tenant-addons"
	fi, err := os.Stat(filepath.Join(fleetRepo, shared))
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("tenant-baseline: stat %s: %w", shared, err)
		}
		// An older starter that predates the shared tree. Say so loudly: the
		// cluster will come up without a tenant CNI and that must not be a
		// silent condition.
		fmt.Fprintf(out, "[scaffold] WARNING: %s is not in this starter — tenant clusters will have NO CNI, NO CoreDNS and NO Metrics API\n", shared)
		return nil
	}
	if !fi.IsDir() {
		return fmt.Errorf("tenant-baseline: %s exists but is not a directory", shared)
	}

	clusterDir := filepath.Join(fleetRepo, "clusters", clusterName)
	file := filepath.Join(clusterDir, "tenant-addons.yaml")
	if err := os.WriteFile(file, []byte(tenantAddonsYAML(clusterName)), 0o644); err != nil {
		return fmt.Errorf("tenant-baseline: write %s: %w", file, err)
	}
	if err := patchFileLines(filepath.Join(clusterDir, "kustomization.yaml"),
		patchKustomizationResource("tenant-addons.yaml")); err != nil {
		return fmt.Errorf("tenant-baseline: patch kustomization.yaml: %w", err)
	}
	fmt.Fprintf(out, "[scaffold] tenant baseline wired (tenant-addons: cilium CNI, coredns, metrics-server)\n")
	return nil
}

// ImageAccel derives the writer spec from the validated options.
func (o *InitOptions) ImageAccel() ImageAccelSpec {
	return ImageAccelSpec{
		Enabled: o.ImageAcceleration,
		S3:      scaffoldsObjectStorage(o.RookMode),
	}
}

// WriteImageAccel scaffolds the per-cluster wiring for the image
// acceleration stack. No-op when disabled.
func WriteImageAccel(fleetRepo, clusterName string, spec ImageAccelSpec, out io.Writer) error {
	_, err := writeImageAccel(fleetRepo, clusterName, spec, out)
	return err
}

// registryDepotCredentialPath is the registry-depot push credential the
// registry-depot overlay references (ensureRegistryDepotSecret mints it).
const registryDepotCredentialPath = "platform/registry-depot/secret.enc.yaml"

// writeImageAccel is WriteImageAccel that also reports whether it wired the
// registry-depot overlay, which references registryDepotCredentialPath: the
// bootstrap commit must then carry that credential (overlayCommitCheck).
func writeImageAccel(fleetRepo, clusterName string, spec ImageAccelSpec, out io.Writer) (credentialWired bool, err error) {
	if out == nil {
		out = io.Discard
	}
	if !spec.Enabled {
		return false, nil
	}
	clusterDir := filepath.Join(fleetRepo, "clusters", clusterName)

	wired := []string{}
	for _, p := range imageAccelPieces {
		if p.needsS3 && !spec.S3 {
			fmt.Fprintf(out, "[scaffold] image-accel: %s skipped (no object-storage mode; it depends on infra-object-storage)\n", p.name)
			continue
		}
		fi, err := os.Stat(filepath.Join(fleetRepo, p.platform))
		if err != nil {
			if !os.IsNotExist(err) {
				return credentialWired, fmt.Errorf("image-accel: stat %s: %w", p.platform, err)
			}
			fmt.Fprintf(out, "[scaffold] image-accel: %s skipped (%s not in this starter)\n", p.name, p.platform)
			continue
		}
		if !fi.IsDir() {
			return credentialWired, fmt.Errorf("image-accel: %s exists but is not a directory", p.platform)
		}
		body := p.yamlFn(clusterName)
		if p.needSecret {
			if err := ensureRegistryDepotSecret(fleetRepo, out); err != nil {
				return credentialWired, err
			}
			if spec.platformListenerSet {
				var err error
				body, _, err = addLayerComponent(body, p.name, storageListenerSetRoutes)
				if err != nil {
					return credentialWired, fmt.Errorf("image-accel: attach the registry route to the platform ListenerSet: %w", err)
				}
			}
			if err := ensureRegistryDepotListener(clusterDir, spec.platformListenerSet, out); err != nil {
				return credentialWired, err
			}
		}
		file := filepath.Join(clusterDir, p.name+".yaml")
		credentialWired = credentialWired || p.needSecret
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			return credentialWired, fmt.Errorf("image-accel: write %s: %w", file, err)
		}
		if err := patchFileLines(filepath.Join(clusterDir, "kustomization.yaml"),
			patchKustomizationResource(p.name+".yaml")); err != nil {
			return credentialWired, fmt.Errorf("image-accel: patch kustomization.yaml for %s: %w", p.name, err)
		}
		wired = append(wired, p.name)
	}
	if len(wired) > 0 {
		fmt.Fprintf(out, "[scaffold] image-acceleration wired (%s; spegel is enabled by bootstrap install)\n",
			joinComma(wired))
	}
	return credentialWired, nil
}

func joinComma(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

// ensureRegistryDepotSecret mints platform/registry-depot/secret.enc.yaml:
// a random ci-pusher credential, bcrypt htpasswd (the only algo zot
// supports), SOPS-encrypted in place with the fleet's own .sops.yaml rules.
// Skips silently when the file already exists (existing-repo installs).
// The plaintext never persists: on any encrypt failure the file is removed
// and the scaffold fails.
func ensureRegistryDepotSecret(fleetRepo string, out io.Writer) error {
	secretPath := filepath.Join(fleetRepo, filepath.FromSlash(registryDepotCredentialPath))
	if fi, err := os.Lstat(secretPath); err == nil {
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("image-accel: %s exists but is not a regular file", secretPath)
		}
		b, err := os.ReadFile(secretPath)
		if err != nil {
			return fmt.Errorf("image-accel: read existing registry secret: %w", err)
		}
		// A leftover from an interrupted earlier run must never be trusted:
		// only accept the file when it carries SOPS metadata.
		if !strings.Contains(string(b), "sops") || !strings.Contains(string(b), "ENC[") && !strings.Contains(string(b), "encrypted_regex") && !strings.Contains(string(b), "age") {
			return fmt.Errorf("image-accel: %s exists but does not look SOPS-encrypted — refusing to keep or overwrite it; inspect and remove it manually", secretPath)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("image-accel: stat %s: %w", secretPath, err)
	}

	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("image-accel: generate registry credential: %w", err)
	}
	password := base64.RawURLEncoding.EncodeToString(raw)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 10)
	if err != nil {
		return fmt.Errorf("image-accel: bcrypt registry credential: %w", err)
	}

	plain := fmt.Sprintf(`# Push credential for the registry depot (zot). htpasswd = bcrypt (the only
# algo zot supports). REGISTRY_PUSH_USER/_PASSWORD are consumed by CI push
# steps. Generated by kube-dc bootstrap init; SOPS-encrypted with this
# fleet's age recipients.
apiVersion: v1
kind: Secret
metadata:
  name: registry-depot-auth
  namespace: kube-dc
  labels:
    kube-dc.com/system: "true"
    kube-dc.com/system-component: registry-depot
type: Opaque
stringData:
  htpasswd: "ci-pusher:%s"
  REGISTRY_PUSH_USER: "ci-pusher"
  REGISTRY_PUSH_PASSWORD: "%s"
`, string(hash), password)

	if err := sopsEncryptToFile(fleetRepo, secretPath, plain, []string{password}); err != nil {
		return fmt.Errorf("image-accel: %w", err)
	}
	fmt.Fprintf(out, "[scaffold] registry-depot push credential minted (ci-pusher, SOPS-encrypted)\n")
	return nil
}

// sopsEncryptToFile writes plaintext SOPS-encrypted to finalPath with the
// guarantees a committed secret needs:
//
//   - plaintext touches disk only as a same-directory 0600 temp file, encrypted
//     in place and removed on EVERY failure path — a crash mid-way leaves only
//     the temp, which the .enc.yaml SOPS creation rule never matches and git
//     never sees as the real secret;
//   - the sops OUTPUT is verified: it must carry SOPS metadata and must not
//     contain any of the mustNotLeak strings (sops encrypts VALUES only; a
//     mis-scoped encrypted_regex would leave the material in cleartext while
//     the file still "looks" encrypted);
//   - the final tracked path appears only via an atomic rename of the verified
//     ciphertext.
//
// NOTE: the temp name must still match .sops.yaml's path_regex (\.enc\.yaml$)
// or sops refuses to encrypt it.
func sopsEncryptToFile(fleetRepo, finalPath, plaintext string, mustNotLeak []string) error {
	// Serialize the whole sweep→write→encrypt→rename sequence per artifact:
	// without the lock, one process's stale-temp sweep can delete ANOTHER
	// process's live temp, and two completing runs race last-rename-wins
	// (codex pass-5, HIGH). The lock lives in the user's cache dir, keyed by
	// the absolute artifact path: flock is machine-local either way, and a lock
	// file inside the overlay would end up committed by wholesale git adds.
	release, err := lockFile(sopsLockPath(finalPath))
	if err != nil {
		return err
	}
	defer release()

	// A hard crash inside the plaintext window leaves the temp behind. Sweep
	// residue from PRIOR crashes first — the stale temp may hold plaintext
	// secret material, and a predictable leftover is exactly what a later
	// wholesale `git add` would stage (codex review 2026-07-27, HIGH).
	// Directory listing + prefix match, not filepath.Glob: a glob would need
	// meta-character escaping of finalPath. A removal FAILURE is an error —
	// proceeding would leave known plaintext residue behind a "success".
	dir, base := filepath.Dir(finalPath), filepath.Base(finalPath)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), base+".tmp-") && strings.HasSuffix(e.Name(), ".enc.yaml") {
				if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
					return fmt.Errorf("remove stale plaintext temp %s: %w", e.Name(), err)
				}
			}
		}
	}
	// Unpredictable name + O_EXCL: nothing can pre-place a file OR a symlink
	// at the temp path to redirect the plaintext write.
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Errorf("temp suffix: %w", err)
	}
	tmp := fmt.Sprintf("%s.tmp-%x.enc.yaml", finalPath, suffix)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create %s: %w", tmp, err)
	}
	if _, err := f.WriteString(plaintext); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("close %s: %w", tmp, err)
	}
	cleanup := func() { _ = os.Remove(tmp) }
	// --filename-override: SOPS picks the creation rule (and so the
	// recipients) by file name. The plaintext is in a temp file, which a rule
	// written for the final path does not match; a broader fallback rule
	// with other recipients would be used instead.
	cmd := exec.Command("sops", "--encrypt", "--filename-override", finalPath, "--in-place", tmp)
	cmd.Dir = fleetRepo
	if outB, err := cmd.CombinedOutput(); err != nil {
		cleanup()
		return fmt.Errorf("sops-encrypt %s: %w (%s)", filepath.Base(finalPath), err, string(outB))
	}
	enc, err := os.ReadFile(tmp)
	if err != nil {
		cleanup()
		return fmt.Errorf("read encrypted %s: %w", filepath.Base(finalPath), err)
	}
	if !strings.Contains(string(enc), "sops") {
		cleanup()
		return fmt.Errorf("sops output for %s does not look encrypted — refusing to keep it", filepath.Base(finalPath))
	}
	for _, leak := range mustNotLeak {
		if leak != "" && strings.Contains(string(enc), leak) {
			cleanup()
			return fmt.Errorf("sops output for %s still contains secret material in cleartext — refusing to keep it (check .sops.yaml encrypted_regex)", filepath.Base(finalPath))
		}
	}
	if err := os.Rename(tmp, finalPath); err != nil {
		cleanup()
		return fmt.Errorf("finalize %s: %w", filepath.Base(finalPath), err)
	}
	return nil
}

// sopsLockPath derives the machine-local lock path for one artifact. Absolute
// so two working directories against the same fleet checkout share the lock.
func sopsLockPath(finalPath string) string {
	abs, err := filepath.Abs(finalPath)
	if err != nil {
		abs = finalPath
	}
	// Keyed by the artifact's path inside its repository, not its absolute
	// path: a private checkout is at a new path on every run, and a key made
	// from that would leave one more lock file behind each time.
	key := abs
	if out, err := cleanGit(filepath.Dir(abs), "rev-parse", "--show-toplevel").Output(); err == nil {
		if rel, err := filepath.Rel(strings.TrimSpace(string(out)), abs); err == nil && !strings.HasPrefix(rel, "..") {
			key = filepath.ToSlash(rel)
		}
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(sopsLockDir(finalPath), fmt.Sprintf("kube-dc-sops-%x.lock", sum[:8]))
}

// sopsLockDir is where the lock file of an artifact lives. It must never be a
// place where the file shows up as an untracked file of a checkout, and the
// temp directory or the cache directory can be exactly that (TMPDIR or
// XDG_CACHE_HOME pointed into the fleet checkout). So, in order:
//  1. the Git directory of the repository the artifact is in (its
//     kube-dc-init/locks): Git never reports what is inside it;
//  2. outside a repository (a scaffold prepared without Git): the user's
//     cache directory, then the temp directory.
func sopsLockDir(finalPath string) string {
	if out, err := cleanGit(filepath.Dir(finalPath), "rev-parse", "--git-common-dir").Output(); err == nil {
		common := strings.TrimSpace(string(out))
		if !filepath.IsAbs(common) {
			common = filepath.Join(filepath.Dir(finalPath), common)
		}
		// Inside a repository this is the only place: when it cannot be
		// created, taking the lock fails and so does the write. Falling back
		// to the cache or temp directory could put the file in the checkout.
		locks := filepath.Join(common, "kube-dc-init-locks")
		_ = os.MkdirAll(locks, 0o700)
		return locks
	}
	if cache, err := os.UserCacheDir(); err == nil {
		if locks := filepath.Join(cache, "kube-dc", "locks"); os.MkdirAll(locks, 0o700) == nil {
			return locks
		}
	}
	return os.TempDir()
}

// patchKustomizationResource returns a patchFileLines patch that appends
// `- <resource>` after the last entry of the resources: list (idempotent).
//
// The entry indentation is taken from the list's OWN first entry rather than
// assumed: kube-dc scaffolds two-space lists, but a hand-reindented file would
// otherwise receive a mismatched entry — mixed indentation in one block
// sequence is a YAML parse error that surfaces later as a Flux failure, far
// from the command that caused it (codex review 2026-07-26).
func patchKustomizationResource(resource string) func([]string) ([]string, bool, error) {
	return func(lines []string) ([]string, bool, error) {
		for _, l := range lines {
			if strings.TrimSpace(l) == "- "+resource {
				return lines, false, nil // already wired
			}
		}
		resIdx := -1
		for i, l := range lines {
			t := strings.TrimSpace(l)
			if t == "resources:" || strings.HasPrefix(t, "resources: #") {
				resIdx = i
				break
			}
		}
		if resIdx == -1 {
			return nil, false, fmt.Errorf("kustomization has no resources: list")
		}
		// Indentation + insertion point come from the existing entries.
		indent := "  "
		insert := resIdx + 1
		if insert < len(lines) {
			trimmed := strings.TrimLeft(lines[insert], " ")
			if strings.HasPrefix(trimmed, "- ") {
				indent = lines[insert][:len(lines[insert])-len(trimmed)]
			}
		}
		for insert < len(lines) && strings.HasPrefix(lines[insert], indent+"- ") {
			insert++
		}
		out := make([]string, 0, len(lines)+1)
		out = append(out, lines[:insert]...)
		out = append(out, indent+"- "+resource)
		out = append(out, lines[insert:]...)
		return out, true, nil
	}
}

func tenantAddonsYAML(cluster string) string {
	return `# Sveltos-delivered addons (Cilium CNI, CoreDNS, …) for managed/nested
# tenant clusters. The ClusterProfiles in platform/tenant-addons select CAPI
# clusters labelled kube-dc.com/tenant-addons=enabled (set by k8-manager on
# every cluster it creates). Without this Kustomization a tenant cluster gets
# NO CNI: nodes NotReady -> csr-approver Pending -> MachineDeployment stuck.
# Scaffolded by kube-dc bootstrap init (image-acceleration stack).
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: tenant-addons
  namespace: flux-system
spec:
  dependsOn:
    - name: platform
  interval: 10m
  retryInterval: 2m
  timeout: 5m
  path: ./platform/tenant-addons
  prune: true
  sourceRef:
    kind: GitRepository
    name: flux-system
`
}

func cdiOSMirrorYAML(cluster string) string {
	return `# CDI OS-image mirror — S3 (RGW) copy of tenant OS images + weekly refresh
# CronJob, so CDI HTTP-source imports stay on-cluster instead of pulling from
# upstream mirrors over the WAN. Pair with the kube-dc HelmRelease value
# osImages.mirrorBaseURL (https://<S3_HOSTNAME>/cdi-os-images) so the console
# hands tenants mirror-backed URLs.
# Scaffolded by kube-dc bootstrap init (image-acceleration stack).
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: cdi-os-mirror
  namespace: flux-system
spec:
  dependsOn:
    - name: infra-object-storage
    - name: platform
  interval: 10m
  retryInterval: 2m
  timeout: 10m
  path: ./platform/cdi-os-mirror
  prune: false
  force: true
  sourceRef:
    kind: GitRepository
    name: flux-system
  postBuild:
    substituteFrom:
      - kind: ConfigMap
        name: cluster-config
      - kind: Secret
        name: cluster-secrets
        optional: true
`
}

func registryDepotYAML(cluster string) string {
	return `# zot container-registry depot — S3-backed (RGW) local registry (anonymous
# read, authenticated push) that the RKE2 embedded registry mirror (spegel,
# enabled by kube-dc bootstrap install) P2P-shares across nodes, keeping
# containerdisk/image pulls off the WAN.
# Scaffolded by kube-dc bootstrap init (image-acceleration stack).
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: registry-depot
  namespace: flux-system
spec:
  dependsOn:
    - name: infra-object-storage
    - name: platform
  interval: 10m
  retryInterval: 2m
  timeout: 10m
  path: ./platform/registry-depot
  prune: false
  force: true
  sourceRef:
    kind: GitRepository
    name: flux-system
  decryption:
    provider: sops
    secretRef:
      name: sops-age
  postBuild:
    substituteFrom:
      - kind: ConfigMap
        name: cluster-config
      - kind: Secret
        name: cluster-secrets
        optional: true
`
}
