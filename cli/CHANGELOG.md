# kube-dc CLI changelog

## Unreleased

## v0.9.41-rc1

Use this CLI with the numbered `v0.9.41-rc1` Fleet starter.

### Installation

- New installations configure the host firewall and OVN transport rules
  automatically. Managed Cluster API Services start without a NodePort.
- When you change the external network and gateway, the installer updates
  the default gateway exclusion. It still checks explicit exclusions.
- For a new single-address installation behind one-to-one NAT, the web
  gateway also handles requests to its public address from inside the
  cluster. This lets the certificate issuer check the HTTP challenge.
  Existing Fleet repositories keep their settings.

### Project access

`kube-dc tunnel list` shows Projects. Add a Project name to see its
targets. On installations with tunnel support, developers and
administrators can open a local port to a Project Service or VM.
`kube-dc tunnel stdio` also works as an SSH proxy command. The
`v0.9.41-rc1` platform chart lets an Organization administrator
turn tunnels off for a Project.

### Registry sign-in

Sign Docker in with `kube-dc registry login <registry>` in a tenant Project.
The command sends the short-lived password to Docker over stdin. Use
`--namespace` and `--expect-host` to check the selected Project and host.
The local command works independently of the console's sign-in button.

### RKE2 is installed from pinned, verified files

- `bootstrap install` no longer runs the install script from `get.rke2.io`.
  The CLI carries the RKE2 install script of its default RKE2 version and
  pushes it to the node. The node downloads the RKE2 release archive and
  checks its SHA-256 before anything on the node is changed. First servers,
  additional control-plane nodes and workers all install this way.
- Nodes need HTTPS access to `github.com` and to the host it redirects
  release downloads to (today `release-assets.githubusercontent.com`), and no
  longer to `get.rke2.io`. For a node that cannot reach them, pass
  `--rke2-archive-url` with an HTTPS address that serves the same archive.
- For another `--rke2-version`, also pass `--rke2-archive-sha256`: the hash of
  `rke2.linux-<arch>.tar.gz` from `sha256sum-<arch>.txt` of that RKE2 release.
  Without it the command stops before it contacts a host.
- `RKE2_DNS_PUBLIC_FALLBACK=true` is no longer supported. The installer never
  replaces a node's resolver. When the download cannot resolve its host, or the
  node's HTTPS proxy, the command says so and the node is not configured.

### Safer defaults for a new RKE2 cluster

- Workers join with their own token (`agent-token`). It cannot add a
  control-plane node. `bootstrap install --join-server` reads the right tokens
  for each role. To join a control-plane node with `--join-token` and
  `--cp-host`, also pass `--join-agent-token`. Existing clusters keep their
  tokens.
- Join tokens no longer appear in the sudo log of the joining node.
- The controller manager, the scheduler and etcd serve metrics on localhost
  only, and RKE2 no longer runs in debug mode.
- `config.yaml` is readable by root only, and the installer no longer prints
  the join token.
- The Kubernetes audit log also records changes that people make to access
  rules, admission rules and Flux objects.

An existing control-plane node gets these settings only when you run
`bootstrap install --force` on it. If your own monitoring reads ports 2381,
10257 or 10259 from the network, keep the old settings until you have changed
it.

## v0.9.40-rc3

This prerelease pairs the CLI with the numbered `v0.9.40-rc3` Fleet starter.

### Prepare Project GitOps

Project GitOps is an opt-in preview. The controller policy now reserves
`_kdc_gitops/` for Project repository credentials. Before enrollment, check
the prefix for existing uses and follow the [operator guide](https://docs.kube-dc.com/platform/project-gitops)
to refresh OpenBao policy generation 9 and verify the installed rules.

### Create a managed VM

On installations that support first-boot disks, the console can attach
Project data disks when a managed VM starts. The request keeps the identity
of each disk across retries. If the request stops, check **Block storage**
for retained volumes before creating more disks.

### Connect through an Organization VPN

Run `kube-dc vpn gateways` to see which Projects you can reach, then
`kube-dc vpn profile GATEWAY` to register a device. Import the file into
WireGuard or select `--engine openvpn` for OpenVPN. On macOS, WireGuard uses
system DNS by default. Choose `--dns vpn` for Project names and the private
tenant console where the operator has enabled it. Replace older WireGuard
profiles without an MTU or missing newly attached networks.

Operators can add `--vpn` to a new `kube-dc bootstrap init` installation.
For existing installations, use `bootstrap/vpn/README.md` in the matching
Fleet starter. VPN remains off until enabled.

## v0.9.40-rc2

This prerelease pairs the CLI with the `v0.9.40-rc2` Fleet starter.

### Connect to a managed VM

When **Connect** offers **CLI certificate**, select your Project context and
run `kube-dc ssh vm PROJECT_NAME/VM_NAME --relay`. The command uses OpenSSH,
requests a short-lived certificate for your identity and verifies the VM's
enrolled host key. If your installation uses a private certificate authority,
pass `--backend-ca-cert PATH_TO_CA_BUNDLE` with the CA bundle from your operator.

### Choose VM installation settings

- `kube-dc bootstrap init` still supports the `shared-rbd` storage mode
  and `--vm-golden` selections for Filesystem images.
- Use `--vm-storage-mode=auto` for storage detection. Use
  `--vm-storage-mode=shared-rbd-live-migration` when you require prepared
  Block storage. Repeat `--vm-golden-block FAMILY` to select individual
  prepared images.
- The default for `--managed-ssh-images` is `auto`. Run
  `kube-dc bootstrap init --help` for the available modes. Use
  `--managed-ssh-images=off` to skip this step during installation.

### Upgrading from an older CLI

As in v0.9.32, the CLI includes `kube-dc app` commands on installations
that offer Applications. The old `kube-dc db` and
`kube-dc bootstrap keycloak managed-ssh` commands are absent. Review scripts
that call them. With `bootstrap init --no-kubevirt`, the generated cluster
configuration excludes KubeVirt.

## v0.9.32

- New `kube-dc app` commands operate the Applications (`apps.kube-dc.com/v1alpha1`) of a Project, on a platform that serves the Application API. They work in the current context's Project, or the one given with `-n`:
  - `app list` shows the Project's Applications (not their previews); `-o json` prints `[]` for none. On an installation that does not run Applications, `app list` and the commands that take an app name say so and point to plain manifests and your own GitHub Actions workflow, instead of reporting the app as missing. `app status <app>` gives one app's state in plain words (conditions, address, release, latest build). Both, and `app builds`, take `-o table|json|yaml`.
  - `app wait <app>` waits until the app is ready for its current spec (`--timeout`, default 15 minutes) and exits 1 when the app needs attention.
  - `app builds <app>` lists an app's builds, newest first. `app logs <app>` prints the latest build's log, or the one named with `--build` (`--tail`, default 200 lines). When the build's pod is gone it prints the tail a failed build recorded, and otherwise says that no tail was recorded. `app rebuild <app>` builds the branch head again, or the commit given with `--commit` (40 hexadecimal characters), and deploys it. `app cancel <build>` cancels a build; its record stays.
  - `app rollback <app>` pins an earlier release, by default the one before the running one (`--to <release>` picks another), until `app resume <app>` deploys the newest release again. `app release retry <app>` runs the release command again for the release that waits on it.
  - `app pause <app>` and `app unpause <app>` stop and resume builds and rollouts; the running version keeps serving while paused. `app open <app>` prints the app's address.
  - `app delete <app> --yes` deletes an Application with the Deployment, address, scheduled jobs and previews it still owns; the Deployment, Service and autoscaler of a detached app keep running. Its data volume `<app>-data` is kept unless you pass `--delete-volume`, whatever `deletionPolicy.volume` the Application was created with: the command sets the policy to match before it deletes, and its output says whether the volume goes. A volume that is not the app's own (it existed before the app), or that belongs to a detached app, is kept in either case. Registry images are kept. A preview cannot be deleted this way: it goes when its pull request closes or it expires.
- `bootstrap init` refuses a configuration that lists a front-door address of the external network (`METALLB_FLOATING_IP`, `NODE_EXTERNAL_IP`, `KUBE_API_ARRIVAL_IP`, an internal VIP) in `EGRESS_GLOBAL_ALLOWLIST` and not in `INGRESS_GLOBAL_ALLOWLIST`. With that shape a Project's request reaches the front door and the Project router drops the reply: console, login, kube-api and S3 time out from every Project Pod and VM, and the cloud shell never becomes ready. List the address in both. An address in neither list, or one that `INFRA_ATTACHMENT_ROUTES` covers, is not affected.
- `bootstrap init --no-kubevirt` now shapes the generated cluster as well as skipping the KVM preflight: the cluster selects `platform/components/no-kubevirt` (no KubeVirt or CDI in the platform render, managed SSH off) and does not select the managed SSH journal (`platform/keycloak/components/vmssh-journal`). `init` hands the choice to the starter's `add-cluster.sh` as `SCAFFOLD_NO_KUBEVIRT=true`, and records it on the reviewed plan. A starter whose `add-cluster.sh` selects the journal but does not declare `no-kubevirt-v1` is refused before anything is written; an older starter without the journal is scaffolded as before, and `init` says the cluster keeps the KubeVirt render.
- `kube-dc bootstrap keycloak managed-ssh` is removed. It wrote the managed SSH journal's realms, epoch and issuer as literal values into the cluster overlay. The journal component now reads its epoch and token from the Secret `keycloak/kube-dc-vm-ssh-journal`, which a Fleet Job creates, and journals every Organization realm; next to it those literal values give Keycloak a variable with two sources, which the API server rejects, and Keycloak does not start. The directory reader it was also a step towards is created by the manager. The command was never in a released CLI.
- The `kube-dc db` commands (`db credentials list|describe|create|rotate|get|delete|issue`) are removed. They managed `DatabaseCredentialPolicy` objects of the deprecated db-manager. Managed databases are managed services: deliver and rotate their credentials with a `ServiceBinding`, a `RotateCredentials` operation or a `ServiceCredentialPolicy`. Existing credential policies keep working; read and change them with `kubectl`.

## v0.9.28

`kube-dc bootstrap init` selects the v0.9.28 starter by default. Fresh
installations publish tenant HTTPS hostnames through ListenerSets and enforce
hostname claims. The shared Gateway keeps login first on port 443. Retrying
or adopting an installation preserves its existing listener placement.

## v0.9.26 — 2026-11-19

Installs platform bundle 0.9.25: the default starter is now `oci://ghcr.io/kube-dc/fleet-starter:v0.9.25` (`sha256:9775313bba4bc67949a870a5df72a28c2a66d7c3f0629fe74fdec546cbbfb095`); v0.9.19 and the v0.9.25 prerelease installed bundle 0.9.16 by default. That starter digest was accepted on a clean twelve-host bare-metal installation into a fleet repository on a self-managed GitLab, with a build of this source that differs only in the default bundle version: `bootstrap init` finished with exit 0 and `bootstrap accept` reported `usable`. Everything below is new since v0.9.19; the v0.9.25 prerelease already had all but the first five items.

- With the 0.9.25 starter, a GitLab token that may not read the group through the API (a fine-grained token without **Group: Read**, or a member of the project only) is enough: the install script then sets Flux up over plain Git, with the same `GitRepository` and `flux-system` Secret. See "Git provider token" in the installation guide.
- `bootstrap init` no longer defers OpenBao initialization and the Keycloak OIDC ceremony when your shell sets no `KUBECONFIG`. Both scripts require the variable; in a shell that relies on the default kubeconfig (for example right after `fetch-kubeconfig --set-current`) `init` finished with "installation action required for openbao-init, keycloak-oidc" on a platform that had converged. The finalize steps now run their scripts with the kubeconfig `init` itself is working through. A `KUBECONFIG` you export still takes precedence.
- `bootstrap init` no longer generates into your fleet checkout. It scaffolds and commits in a private checkout of the commit your branch is on, pushes exactly that commit to that branch, and only then fast-forwards your checkout with Git's own merge. A run that fails before the push (scaffold error, validation, rejected push) leaves your checkout exactly as it was, so a retry in the same checkout needs no cleanup: nothing is reset, cleaned or left behind, including the registry-depot credential an interrupted run used to leave untracked. Only the installer's own output is committed; unrelated files and staged drafts in your checkout are neither published nor changed, and no repository hook runs. If your branch moved or you switched branch while `init` was generating, nothing is pushed. If a local change overlaps the new commit, the commit is on the remote but your checkout is left as it is, with the file named: fix it, run `git pull --ff-only`, and re-run `init` to continue. `init` now refuses a detached HEAD. While the private checkout exists the fleet scripts read a private snapshot of your kubeconfig (`$KUBECONFIG`, or `~/.kube/config`), so a token their `kubectl` refreshes is not written into a kubeconfig kept in the checkout. `init` refuses a fleet that has a symlink under `clusters/<cluster>` or `platform` (or leading there): it writes and checks those files by their own paths. Two things are outside that guarantee, when you keep them inside the checkout yourself: a credential cache under a `HOME` that is in the checkout (an exec credential plugin refreshes it), and a file named by `GIT_TRACE*`.
- `bootstrap init` publishes only to the repository Flux is installed for, and only what is safe to publish. The push goes to the one URL Git itself resolves (`pushurl` and `pushInsteadOf` applied), and that URL must name the owner and repository given to Flux. An SSH push URL must also be the SSH address the provider's API (GitHub or GitLab, at the provider host) reports for that project, login and port included, so a push cannot land on another instance that answers on the same host name. `init` connects to exactly the host and port written in that URL: `Host` aliases and `HostName`/`Port` entries of the SSH configuration are not applied to this push. Before the push, every version of the files `init` manages for the cluster (`age.key`, the registry-depot credential, each `*.enc.yaml` of the overlay) in the commits the remote does not have yet is checked: the age key must not be among them and every other one must be fully SOPS-encrypted and must not carry kubectl's `last-applied-configuration` annotation (a readable copy of the Secret). The tip being published is checked the same way on a resume, also when the remote already has it. A push counts as done only when the remote branch is at the pushed commit.
- Secrets `init` encrypts are now encrypted with the SOPS creation rule of their final path. They were encrypted under a temporary file name, so a rule written for one exact path was skipped in favour of a broader fallback rule with other recipients.
- `rook-ceph-pvc` can split Ceph across two kinds of storage. New optional cluster-config keys add a second OSD set from another StorageClass (`CEPH_CAPACITY_OSD_STORAGE_CLASS`, `_COUNT`, `_VOLUME_SIZE_GB`, `_DEVICE_CLASS`, `_PORTABLE`), name the CRUSH class of the existing set (`CEPH_OSD_DEVICE_CLASS`), pin `ceph-block`, the bucket index and the bucket data to a class (`CEPH_BLOCK_POOL_DEVICE_CLASS`, `CEPH_RGW_METADATA_DEVICE_CLASS`, `CEPH_RGW_DATA_DEVICE_CLASS`), and make the bucket data pool erasure-coded (`CEPH_RGW_DATA_EC=4+2`). `init` validates them against the OSD counts and writes them as patches in the cluster's object-storage overlay; the shared Fleet mode is unchanged, and an overlay without these keys is generated exactly as before. Erasure coding must be chosen before the first install: Ceph cannot convert an existing pool.
- The automatic managed-services storage budget for `rook-ceph-pvc` derives from the OSDs that hold `ceph-block`, and the primary OSD count and size now follow the same precedence as the generated configuration (`--ceph-osd-count`, then `--set CEPH_OSD_COUNT`, then the Fleet default). A cluster configured only through `--set CEPH_OSD_COUNT` or `CEPH_OSD_VOLUME_SIZE_GB` gets a budget computed from those values instead of the Fleet defaults.
- `rook-ceph-pvc` refuses values that Flux would hand to Rook as something else: a `--ceph-storage-class` that YAML reads as a number, boolean or null (`123`, `yes`, `null`), and a `--set CEPH_OSD_COUNT` or `CEPH_OSD_VOLUME_SIZE_GB` that is not a decimal >= 1 without leading zeros (`0` reached Rook as 0, `010` as 8) unless the dedicated flag replaces it.
- `bootstrap` subcommands (other than `init`, which sets it after verifying the key, and the `gpu` group) give SOPS the fleet checkout's `age.key` (`SOPS_AGE_KEY_FILE`) when it is a well-formed key and the operator set neither `SOPS_AGE_KEY_FILE` nor `SOPS_AGE_KEY`: on macOS a key that exists only in `~/.config/sops/age` is then found by day-2 commands too.
- `bootstrap init` refuses a checkout whose `.git` is a file (a linked worktree or `--separate-git-dir`) before it pulls a starter; before, the starter was extracted and left uncommitted.
- A starter replacement killed inside `git rm` (deletions not yet staged) resumes like one stopped after it.

## v0.9.19 — 2026-11-06

Installs platform bundle 0.9.16, like v0.9.18. Its default starter, `oci://ghcr.io/kube-dc/fleet-starter:v0.9.16`, now points at `sha256:691a397472cda578e402e0469965f382eb55bd5a5430d2278c1178b2ace61f9b`. It is built from the same fleet revision as the `v0.9.16-macos.2-rc` candidate (`sha256:8b3209e0…`), with which a ten-host installation was run from a Mac, and differs from it only in its version label. Against the earlier v0.9.16 starter (`sha256:e61c7f9d…`) only the workstation scripts (`bootstrap/*.sh`, `scripts/dump-cluster-state.sh`) and `.gitignore` changed: they run on macOS (Bash through `env`, portable `sed`, the age key also where SOPS looks on macOS).

- A rerun of `bootstrap init` after a first run that stopped before writing `clusters/<name>` needs no fresh clone. When the input's starter changed, or its tag now points at a different digest (the macOS fix above reaches a stopped Mac installation this way; the registry must be reachable), init downloads and verifies the requested starter, then replaces the imported one: one commit removes it and the next imports the new one. A failed download changes nothing, and a later failure puts the old starter back. Edited starter files, other uncommitted changes and ignored files of the operator's inside the starter trees are refused, with the files named. A plan saved before keeps the starter it reviewed: run a new dry run to pick up a moved tag.
- Once `clusters/<name>` exists, init keeps the starter the checkout was installed from, whatever the input, the CLI's default or a plan saved by an older CLI selects (changing it is an upgrade, which init does not do), and warns when the input or the plan names another one.
- With `--fleet-mode=existing-repo`, the starter's import commit takes only the starter's own paths, never other files of the operator's. Keep local files out of the checkout or list them in `.gitignore`: a file hidden only by `.git/info/exclude` stops init at its next clean-tree check, and one hidden only by the global excludes file is refused before the import. With `--fleet-mode=new-repo`, a clone with history is committed with the files init allows there (`README`, `LICENSE`, `docs/`, `clusters/`, `.gitignore`), and any other file is refused, as before. An `age.key` already in the directory must be ignored by Git (not re-included by a later rule such as `!*.key`), or the import is refused and undone. Init's own commits run no Git hooks and are not signed, as before.
- A `.sops.yaml` that an interrupted key generation left with no recipient, or did not create, next to the `age.key` it generated, is completed: init enrolls that key, commits `.sops.yaml` alone and adds the key to the SOPS default keys files (on macOS also `~/Library/Application Support/sops/age`). It does this only while nothing in the repository is encrypted. Before, init stopped with ".sops.yaml lists no age recipients".
- During init, every SOPS call, the CLI's and the Fleet scripts', also gets the age key init verified as a recipient (`SOPS_AGE_KEY_FILE`, as an absolute path), next to the keys file SOPS reads by default.
- `bootstrap init` checks for Bash 4.4 or later first in `PATH` (macOS `/bin/bash` is 3.2; the fix is `brew install bash`), and for `jq` and `curl` when it pushes, before it changes anything.
- `bootstrap config set` takes the Git host from the checkout's origin, as `init` does, so a push to a self-managed GitLab needs no `--provider-host`. A `--provider-host` that differs from origin, or an origin with several push URLs, is refused before anything is written.

## v0.9.18 — 2026-11-05

Installs platform bundle 0.9.16, like v0.9.17. Same code as v0.9.18-rc.1, accepted by a clean ten-host bare-metal installation driven only by the CLI and the installation guide: `bootstrap init` exited 0 and `bootstrap accept` reported `usable`, 30 minutes from host installation to acceptance. Platform database and OpenBao backups were verified, and tenant checks passed: front-door names from a Project pod, a golden-image VM over SSH, and managed PostgreSQL with a completed backup and a `verify-full` client. `kube-dc bootstrap --config FILE --review-only` opened the same input with no review errors, and its saved draft generated the same fleet. Guided execution from the TUI remains unqualified; install with the documented `bootstrap init` commands. Changes since v0.9.17 are listed under v0.9.18-rc.1.

## v0.9.18-rc.1 — 2026-11-05 (prerelease: TUI and input review)

Installs platform bundle 0.9.16, like v0.9.17. This candidate brings the guided installer into `kube-dc bootstrap` and is for reviewing and saving site inputs; the installation procedure stays on v0.9.17 until a full installation with this build passes.

- The New Cluster form in `kube-dc bootstrap` (Fleet / Contexts / New Cluster) keeps the complete site input across tabs; `kube-dc bootstrap --config FILE --review-only` opens it for review and private save with installation disabled. `b`/`f` and `Ctrl+u`/`Ctrl+d` page long panels.
- Storage review covers one to ten hosts, several disks per host, explicit copies and monitor placement; host inspection over SSH verifies the selected device identity and classifies occupied devices.
- `bootstrap init` binds a private Git provider host (`--provider-host`, for example a self-managed GitLab) for push and Flux, and checks the starter supports it; Python with PyYAML is a checked prerequisite.
- Guided execution from the TUI is guarded and not yet qualified for production use; install with the documented `bootstrap init` commands.
- The `bootstrap init` panel accepts Ceph device paths the flags and `--config` accept: a `/dev/` prefix and stable `/dev/disk/by-id/...` paths. Before, an input file naming disks that way loaded and saved correctly but showed false errors on the Ceph rows in Review.

## v0.9.17 — 2026-11-05

Installs platform bundle 0.9.16 (`oci://ghcr.io/kube-dc/fleet-starter:v0.9.16`, the starter accepted by a clean ten-host installation with this CLI's front-door fix).

- A new installation with managed services on, whose `metallb-l2` front-door VIP is on the node network (inside `INFRA_ATTACHMENT_ROUTES`) and whose Envoy runs on control-plane nodes, gets an internal front door for Projects: dual-homed Project Pods otherwise reach the VIP only over the locked infra NIC, so S3, managed database backups, Keycloak and the console timed out from Projects. `bootstrap init` reserves an internal Envoy VIP and anchors on the external network, adds the VIP to both global allowlists, binds the anchors during finalization and answers every name under the domain except `kube-api` with it in Project DNS. With Envoy on dedicated ingress workers it warns instead; `none` and `metallb-bgp` layouts are left to the operator. Existing installations are not changed.
- `bootstrap anchors apply` accepts `user@host` in `EXT_NET_ANCHOR_SSH_HOSTS` and `--ssh-host-map`.
- The `bootstrap init` panel has a Certificates section: TLS mode (`acme`, `acme-dns01-route53`, `acme-dns01-cloudflare`, `byo-wildcard`), the wildcard certificate and key files, a private CA bundle and the DNS-01 settings, including Cloudflare DNS-01 for the wildcard only under `acme`. Before, these were reachable only as raw keys in the environment editor. File rows accept only an absolute path, and Review applies the same TLS and DNS-01 checks as the flags. `--gpu-kubeconfig` no longer stops the panel from opening, so an enabled GPU platform can be chosen there.
- The panel keeps every Ceph node of a multi-node layout (up to 16, "More Ceph nodes"); before, a configuration with more than three lost the rest. PAYG and site components set in a configuration now survive panel edits and appear in the equivalent command.

## v0.9.16 — 2026-11-04

Installs platform bundle 0.9.16 by default (`oci://ghcr.io/kube-dc/fleet-starter:v0.9.16`). The bundle rebuilds every platform image and chart from one set of sources: manager, routing gateway, KMS plugin, backend, tenant and admin consoles, Kubernetes manager, managed services, OS mirror and the cloud shell. Legacy db-manager is not part of it.

- `--set GRAFANA_TENANT_MODE=project` gives every Project its own Grafana organization, for installations whose Projects belong to different end customers. The default stays `org`.
- Installer behaviour is otherwise that of v0.9.14.

## v0.9.14 — 2026-11-02

Installs platform bundle 0.9.11. Same code as v0.9.14-rc.2, accepted by a clean ten-host bare-metal installation driven only by the CLI and the installation guide, with no hand-written overrides: `bootstrap init` exited 0 and `bootstrap accept` reported `usable`, 30 minutes from host verification to acceptance. Tenant checks passed: pod networking, a golden-image VM reachable over SSH, and managed PostgreSQL with verified TLS and a completed backup. Since v0.9.13:

- `bootstrap init` derives what a bare-metal, private-CA installation used to add by hand: platform databases and OpenBao on the manager nodes, Keycloak database backups trusting the private CA, `ceph-block` as the default class with shared VM disks, and further excluded external addresses (`EXT_NET_EXTRA_EXCLUDE_IPS`). It prints each decision. Existing installations are not changed.
- A transient API error no longer ends the convergence watch, and a watch that ends prints why and what to run.

## v0.9.14-rc.2 — 2026-11-02

Fix from the fifth ten-host rehearsal (rc.1), which installed cleanly but exited with "action required for reconcile".

- While `bootstrap init` watches the platform converge, a failed read in its check for stalled managed-services operator installs (an API server busy with the platform rollout) is retried at the next poll instead of ending the watch. Only a release stalled during an upgrade or after both resets, or a cluster that is not the overlay's, still stops it.
- When convergence is not confirmed, `bootstrap init` now prints the reason and what to run, instead of naming only the step.

## v0.9.14-rc.1 — 2026-11-02

A new installation needs no hand-written Kustomize overrides for what a bare-metal, private-CA installation previously had to add. `bootstrap init` derives it from inputs it already has and prints each decision; existing installations are never changed, because a resumed run does not add any of this.

- Grafana's and Keycloak's PostgreSQL run on the manager nodes, one instance per node, on `local-path`, when three or more nodes carry `kube-dc-manager=true`. OpenBao's members follow when there are three or more.
- Keycloak's PostgreSQL is archived and backed up daily like Grafana's, and the RKE2 etcd snapshot bucket is created, when Ceph object storage is installed and exposed. With operator-supplied TLS and a private CA, both databases' backups trust that CA.
- Replicated `ceph-block` becomes the default StorageClass when VM disks are on shared RBD; `local-path` stays available by name.
- `EXT_NET_EXTRA_EXCLUDE_IPS` reserves further addresses or ranges of the external network (comma-separated), checked against `EXT_NET_CIDR` in the plan.

## v0.9.13 — 2026-11-02

Installs platform bundle 0.9.11. Same source as v0.9.13-rc.8, accepted by a clean ten-host bare-metal installation driven only by the CLI: self-managed GitLab, a private CA with operator-supplied TLS, a MetalLB VIP, ten-node Ceph with three copies and managed services. The release candidates below list every change since v0.9.12. In short:

- `bootstrap init` installs its exact tool versions, works with self-managed GitLab, checks Linux 7.0 kernels and empty OSD disks (every BlueStore label copy) before writing anything, and attaches site components to the generated Flux layers.
- A fresh private-CA or operator-TLS installation no longer stalls, and re-running `init` after any interruption resumes it, including an OpenBao initialization that stopped half-way.
- Finalization waits for the front door and Keycloak, unseals every OpenBao member, survives lost Kubernetes exec responses, and repairs platform database backups that started before their bucket credentials existed.
- `bootstrap accept` trusts the installation's private CA and checks the tenant gateway reliably.

## v0.9.13-rc.8 — 2026-11-02

- When finalization clears a platform database backup stuck in `walArchivingFailing` (on a fresh installation this is the database's first backup), it starts a replacement backup with the same settings, so the database has a base backup now instead of after its next daily run.

## v0.9.13-rc.7 — 2026-11-02

Fixes from the second ten-host rehearsal's finalization (rc.6).

- Finalization waits for what it talks to: the front-door layer and, where one exists, the Keycloak HelmRelease. Installations running Keycloak 26 as a plain Deployment no longer wait out the whole budget.
- Re-running `bootstrap init` completes an OpenBao initialization that stopped after committing its shares, and the generate-root ceremony survives a lost Kubernetes exec response instead of abandoning a share that landed.
- Platform databases whose WAL archiving started before their bucket credentials existed are reloaded during finalization, and the backups that failure left stuck are cleared so the daily base backups run.

## v0.9.13-rc.6 — 2026-11-02

Fixes from the second ten-host rehearsal (rc.5).

- `bootstrap init` starts finalization only when the platform's HelmReleases are Ready, not as soon as the platform layer is applied, so Keycloak setup no longer runs out of time while Ceph and the VIP are still coming up. It waits up to 45 minutes and finalizes either way.
- OpenBao members that start together with the leader join it reliably: the Raft join is retried while the new leader becomes active.
- Re-running `bootstrap init` after OpenBao init committed its shares but stopped before finishing no longer tries to initialize again: it unseals every member from the committed shares, installs controller auth with a single-use root token that it revokes, and marks OpenBao finalized.

## v0.9.13-rc.5 — 2026-11-02

Fixes from the first full run of rc.4 on the ten-host rehearsal.

- The OSD disk check reads every BlueStore label copy (0, 1, 10, 100 and 1000 GiB). A disk wiped only at its start, whose later copies still name an old Ceph cluster, is no longer reported empty; Rook would have skipped it.
- On a resumed `init`, an OSD the existing overlay selects is never reported as "from an earlier Ceph cluster" while this cluster's monitors are still starting; the check asks you to wait and re-run instead.
- `bootstrap accept` waits briefly for the gateway's MAC binding after its ARP probe, so a healthy gateway is no longer reported as untestable.
- A self-managed GitLab served on a non-default HTTPS port (`https://host:8443/...`) is bootstrapped on that port.

## v0.9.13-rc.4 — 2026-11-01

Release candidate for the fixes found in a ten-host bare-metal rehearsal with a self-managed GitLab, a private CA, a MetalLB VIP and ten-node Ceph. Installs on that shape no longer need manual `kubectl`, Flux or file edits.

- `bootstrap init` installs the starter's exact, checksummed tool versions into `~/.kube-dc/tools/bin` (with `--yes` or consent) and uses them first for every bootstrap command.
- Push tokens are bound to the Fleet remote's host: `GITHUB_TOKEN`/`GH_TOKEN` only for github.com, `GITLAB_TOKEN` only with `--provider=gitlab`, and otherwise the credential glab or gh stored for that exact host. The standalone `openbao init`, `keycloak init` and `keycloak sso` commands use only that stored credential for a non-github.com HTTPS remote, so sign in with `glab auth login --hostname <host>` (or `gh auth login`). `openbao init` and `keycloak init` no longer send a GitHub token to a GitLab remote; an SSH remote needs no token. Self-managed GitLab hosts reach Flux bootstrap.
- A fresh cluster with a private CA or an operator-supplied wildcard certificate no longer stalls: the namespaces of those root-level objects are created with them.
- `existing-repo` mode imports the starter into a repository that already has its own content (for example `ansible/` or `install/`), keeping that content.
- Rook Ceph overlays check that every node runs Linux 7.0 or later before writing anything. Multi-node Ceph accepts up to 16 OSD servers, `CEPH_MON_NODES` pins the monitors, and new overlays include the `ceph-block` class.
- `KUBE_DC_INIT_SITE_COMPONENTS` (`--site-components`) attaches Kustomize Components from the Fleet repository to the generated Flux layers.
- A resumed `init` accepts the OSD disks Ceph already owns when the overlay selected them, keeps the installed Flux, and no longer re-commits unchanged TLS material.
- `openbao init` unseals every member, including followers the StatefulSet starts later; `openbao unseal` waits for them too.
- `bootstrap accept` trusts the installation's private CA, and on an idle cluster probes the tenant gateway from the default VPC before deciding.
- A MetalLB VIP is no longer treated as single-IP NAT, so the API passthrough listener is kept.
- `fetch-kubeconfig --server` writes a control-plane address while the VIP is not serving yet.
- With managed services on, the generated `platform.yaml` stays valid YAML; `init` refuses to commit an overlay file that does not parse, and rolls back a failed first run without touching ignored files such as `age.key`.
- Raw OSD devices given as `/dev/disk/by-id/...` paths keep their `/dev/` prefix, which Rook needs to match them.

## v0.9.11 — 2026-10-29

- Add typed platform API commands, capability discovery, machine identities, and MCP integration for supported installations.
- Verify downloaded update binaries against release checksums.
- Reconcile fresh-install component, image digest, Services catalog, and Keycloak theme pins. Scan the portable starter for installation identities and verify its manifest and file modes.
- Use ManagedServices for new databases; exclude legacy db-manager from the fresh-install profile.
- Keep billing available as an explicit installation option, with provider `none` and PAYG disabled by default.
- Include the accepted KMS ownership, PostgreSQL CA and credential isolation, backup bucket compatibility, admission, and verified console transport corrections in the coordinated platform release.
- The CLI release is one artifact in the 0.9.11 bundle. Use the matching starter only after its final publication and installation acceptance; existing installations retain their own rollout and migration requirements.

- `kube-dc secrets get --value`, `secrets delete --destroy` and `secrets consumers` no longer need the backend where the installation serves the typed operations: the value comes from `managedsecretvalues` (with its storage metadata), destruction from `managedsecretversiondestructions` with `allVersions` before the ManagedSecret is deleted, and the consumer scan reads workloads with your credentials. Output is unchanged. Managed-service credentials and older installations keep the backend route.
- `kube-dc secrets import` adopts a Secret without the backend where the installation serves `managedsecretvalues`: it reads the source Secret with your credentials, creates the ManagedSecret with sync off, writes the first version (removing the ManagedSecret again if that fails), then turns sync on to the source Secret. `secrets create` writes its first value the same way. Cross-namespace import still needs `--cross-namespace`.
- `kube-dc kms rotate`, `kube-dc db credentials get|issue|rotate` and `kube-dc secrets destroy-version` use the typed `platform.kube-dc.com` operations where served (RBAC on `kmskeys/rotate`, `databasecredentialpolicies/issue|rotate`, `databasecredentials` and `managedsecrets/destroy-version`), else the backend route; output is unchanged.
- `kube-dc secrets put` writes through the typed `managedsecretvalues` operation where the installation serves it (RBAC `update managedsecretvalues`; audited by the installation), else the backend route.
- `kube-dc kms encrypt|decrypt` use the typed `platform.kube-dc.com` operations (`kmsencryptions`, `kmsdecryptions`) where the installation serves them: Kubernetes RBAC on `kmskeys/encrypt` and `kmskeys/decrypt` decides, and the installation audits each call. Elsewhere they keep the backend route. Output and flags are unchanged.
- The CLI knows what it talks to and keeps working with older and newer installations:
  - Before a Project command, it reads the installation's contract from `/.well-known/kube-dc-config`: the platform release and the CLI versions it accepts. It refuses to run when the installation requires a newer CLI (`kube-dc update`), and says when a newer one is recommended. An installation without a contract, or one that cannot be reached, never blocks it.
  - It asks Kubernetes discovery which APIs the cluster serves, and uses the newest one, falling back to the backend route older installations have. Both answers are cached for an hour per installation.
- `kube-dc kms keys list|describe|create|delete` can use the Kubernetes KMSKey resource directly, with the same output and checks. They do so only where the cluster serves it and the installation declares that its platform audit log records Kubernetes calls on `security.kube-dc.com` (`audit.kubernetesGroups` in the contract). Everywhere else they keep the backend route, which writes the audit events itself. Encrypt, decrypt and rotation still use the backend.
- `kube-dc certificates list|get|request|delete` and `kube-dc db credentials list|describe|create|delete` follow the same rule for ManagedCertificate and DatabaseCredentialPolicy: native where the cluster serves the resource and the installation audits `security.kube-dc.com`, the backend route everywhere else. Renewal, credential values, issue and rotate still use the backend.
- The CLI keeps itself current. In an interactive terminal it checks for a newer release at most once a day, in the background. It installs one only when the binary matches the SHA-256 in the release's `checksums.txt`. Signed checksums are prepared and can be made mandatory later. It replaces itself atomically and says so after the command finishes. It never updates development builds, in CI, when output is not a terminal, from `kube-dc credential` (the kubectl plugin), for binaries managed by Homebrew, Nix or Snap, or when its directory is not writable. Set `KUBE_DC_NO_UPDATE=1` to turn it off. `kube-dc update` (and `--check`) does the same on demand.

## v0.9.10 — 2026-10-07

- Pin the kube-dc platform set qualified on cloud in the matching `v0.9.10` fleet-starter: chart, manager, backend, console and admin console move together. The starter also includes the qualified managed-service observation and native-resource metrics corrections. Native operator, kamaji and other pins are unchanged.
- Give every Floating IP and LoadBalancer Service exactly one External IP. The manager names it from its owner, so a retry can no longer create a duplicate, and removes duplicates left by earlier versions that kept a Floating IP Not ready.
- The console shows why a Floating IP, External IP or LoadBalancer is not ready, confirms an ambiguous VM delete before reporting it failed, checks managed-cluster worker sizes against project limits and quota, and sends security headers (CSP, HSTS, frame denial) on every page.
- Organization members are managed by the platform's own Keycloak credential after Kubernetes authorizes the caller; tenant accounts hold no Keycloak admin role, and the manager revokes earlier grants except partner service accounts.
- An Organization Group binds a custom Role only if it grants nothing beyond the four standard Project roles combined; otherwise it raises a `RoleNotBindable` event.
- Keep managed-service observations fresh with fair scheduling, bounded polling throughput and fewer duplicate backup checks. Preserve stale warnings and readiness safeguards.
- Resolve database metrics through the controller-reported native resource identity, including services with generated native names.
- New installations run upstream Keycloak 26.8 (`quay.io/keycloak/keycloak`) with a CloudNativePG database instead of the Bitnami chart, whose free images stopped at 26.3. The kube-dc login theme, the `keycloak` Service and admin Secret, metrics and the OIDC finalizer are unchanged. Existing installations keep their release.
- Every Organization's `kube-dc` sign-in client, and the platform `kube-dc-admin` and `sso-broker` clients, accept only their own callbacks: the console, the API reference, and the CLI's local callback. They previously accepted any redirect address, so a crafted link to the real sign-in page could hand a login to another site.
- Keep startup acceleration disabled in new installations until local qualification.

## v0.9.9 — 2026-10-06

- Bound generated ClickHouse Keeper names for fresh local services with long names. Preserve existing signed roots and qualified accelerated profiles.
- Pin the reviewed hub correction in the matching `v0.9.9` fleet-starter. Preserve the qualified runner, manager, native operator, backend, UI and chart pins.
- Keep startup acceleration disabled in new installations until local qualification. Provider catalogs use the annotation keys consumed by each adapter.

## v0.9.8 — 2026-10-06

- Preserve the signed Kafka cluster and node-pool identities when a shared service is retained. Replacement brokers continue to receive the scoped API access needed to read their existing credentials.
- Pin the reviewed runner repair in the matching `v0.9.8` fleet-starter. Preserve manager, hub, native operator, UI, backend and chart pins.
- Keep shared startup acceleration disabled in new installations until local qualification. This refresh does not establish a cold-engine startup guarantee.

## v0.9.7 — 2026-10-06

- Fix a blocked Kafka startup retry: let the services hub request a native PodSet retry after its exact engine UIDs are durably attested. The manager continues to reject changes to workloads, ownership and credentials.
- Pin the reviewed manager repair in the matching `v0.9.7` fleet-starter. Preserve other platform, UI, backend, service-controller and native operator pins.
- Keep shared startup acceleration disabled in new installations until local qualification. This refresh does not establish a cold-engine startup guarantee.

## v0.9.6 — 2026-10-06

- Pin the reviewed ClickHouse startup topology bounds and services observation recovery in the matched `v0.9.6` fleet-starter. Include the read-only native and archive inventory and the retirement-only admission probe required for safe retained-service cleanup.
- Preserve all existing platform, UI, backend and native operator pins. Existing installations retain their own Fleet settings.
- Keep shared startup acceleration disabled in new installations until their local ownership, credential, TLS, capacity and backup checks pass. This artifact refresh does not establish a cold-engine startup guarantee.

## v0.9.5 — 2026-10-06

- Pin the reviewed manager admission repairs, MariaDB initialization-claim provenance, MySQL helper image dispatch, and services accounting and archive-retirement fixes in the matched `v0.9.5` fleet-starter.
- Validate the exact compiled catalog, native operator image pins, and generated installation manifests. Existing installations retain their Fleet pins.
- Keep startup acceleration disabled in new installations until local ownership, credential, TLS, capacity, and backup qualification. This artifact refresh does not establish a cold-engine startup guarantee.

## v0.9.4 — 2026-10-06

- Verify MariaDB and Kafka operator attestations against their configured executable versions independently of their Helm chart versions. Reject drift in the live MariaDB and Strimzi operator, topic-operator and user-operator image pins.
- Use the matched `v0.9.4` fleet-starter with the same reviewed manager, services controllers and native operator artifacts as v0.9.3. Existing installations retain their Fleet pins.
- Keep additional startup acceleration profiles disabled until local qualification. This patch fixes component verification and does not claim a cold-engine startup guarantee.

## v0.9.3 — 2026-10-05

- Refresh the matched fleet-starter with the reviewed manager, commercial services controllers and family operators deployed on Stage and Cloud. Preserve installation-specific authorization, catalog ownership and commercial writer identities.
- Validate independent ClickHouse operator and metrics image repositories. Include the exact Strimzi operator, topic-operator and user-operator image pins in managed-services installation and component verification.
- Keep additional shared-startup profiles disabled in new installations until their local ownership, credential, TLS and backup safeguards are qualified. This artifact refresh does not establish a cold-engine startup guarantee.
- Verify published image/chart digests, generated installation manifests, compiled service catalog, monitoring and bootstrap ordering before publication.
- Existing installations retain their Fleet pins; this CLI release does not upgrade them automatically.

## v0.9.2 — 2026-10-04

- Use the matched `v0.9.2` fleet-starter with the qualified services runtime, including faster operation convergence and PostgreSQL recovery-window refresh after a primary timeline change.
- Align the new-installation PostgreSQL catalog with its compiled adapter and pin every packaged component explicitly. Keep installation-specific activation receipts out of the starter.
- Preserve existing UI, backend and sibling image pins. New installations keep startup acceleration disabled until their own ownership safeguards are qualified.
- Validate registry artifacts, generated installation manifests and compiled catalog contracts. The clean-install evidence remains the v0.9.1 qualification; this refresh does not claim another fresh-install run.
- Existing installations retain their Fleet pins; this CLI release does not upgrade them automatically.

## v0.9.1 — 2026-10-03

- Install the six managed-service families with verified Development and Production plans using the matching `v0.9.1` fleet-starter artifact.
- Add guarded managed-services enablement, rebuild preparation and a read-only `bootstrap services verify` gate for installation and component upgrades.
- Correct first-install API endpoint discovery, Flux controller/policy ordering and OpenBao initialization ordering. Preserve verified TLS, backup admission and live GitOps target checks.
- Qualify a clean single-node development installation and a verified-TLS tenant service backup, RestoreToNew and confirmed deletion. A bounded Flux source-controller replacement also recovered artifact retrieval without policy changes.
- Existing installations retain their Fleet pins; this CLI release does not upgrade them automatically.

## v0.8.3 — 2026-09-16

- Complete the aligned UI migration bundle with correct handling of successful empty RGW key-deletion responses.

## v0.8.2 — 2026-09-16

- Align the UI migration bundle after live acceptance: encode S3 copy-source headers for Unicode object names and retry temporarily unavailable project-terminal log verification.

## v0.8.1 — 2026-09-16

- Ship the corrected console quota/log routing and complete matching platform, UI and starter bundle.
- Preserve v0.8.0 artifacts; use v0.8.1 for new installations and UI migrations.

## v0.8.0 — 2026-09-16

- Align the CLI and fleet starter with the v0.8.0 platform, controllers and managed services.
- Fresh installations use the new tenant/admin consoles and matching Keycloak theme.
- Root UI configuration and backend Console API v1 are installation-specific, with verified upstream TLS and one-use terminal tickets.

## v0.7.12

- Control-plane servers installed with this version get a kube-apiserver audit
  policy. `bootstrap install` and the fleet's `bootstrap/rke2/install-server.sh`
  write `/etc/rancher/rke2/kube-dc-audit-policy.yaml` and set `audit-policy-file`
  in the RKE2 config. It records at Metadata level, with no request or response
  bodies:
  - every Secret request;
  - pod log, exec, attach, port-forward and proxy access;
  - Pod and workload-controller writes by anyone other than kube-system
    controllers and nodes;
  - writes to managed-service intents.

  The log is `/var/lib/rancher/rke2/server/logs/audit.log` on each server. RKE2
  rotates it at 100 MB and keeps up to 10 rotated files, none older than 30 days
  (about 1.1 GB with the active log). Existing servers are not changed: do not
  re-run the installer on a live server to enable it, because a re-run
  regenerates `config.yaml`. Never pass a credential as a `kubectl exec`
  argument: request URIs are recorded.
- `kube-dc login --device-code` signs in from an SSH session or a machine without
  a browser: open the displayed URL on another device, enter the code and approve.
  Credentials and kubeconfig are saved on the machine running the CLI. If Keycloak
  rejects it, a platform administrator enables the OAuth 2.0 Device Authorization
  Grant on the Organization's `kube-dc` client.
- Login discovers and embeds the Kubernetes API's CA certificate when needed,
  over the backend's verified HTTPS endpoint, and verifies the API before saving
  the context. No existing kubeconfig is required. On an older installation
  without discovery, pass a trusted CA bundle with `--ca-cert`. Login keeps
  existing kubeconfig fields: proxy and TLS server names, CA file references.
- `bootstrap openbao` no longer lets the controller-manager token write the KV
  prefix reserved for managed services.
- This CLI and the fleet-starter carry `v0.7.12`, the platform release version.

## v0.7.9

One version across the whole platform again. Every image we ship, the chart,
this CLI, the cloud-shell image and the fleet-starter carry `v0.7.9`, rebuilt
from main — the 0.7.5-0.7.8 line had drifted far enough apart that the release
tooling refused to run (kube-pod was still pinned to a v0.7.5 CLI while v0.7.8
was released). A v0.7.9 CLI installs a v0.7.9 cluster.

No CLI behaviour change of its own beyond what 0.7.6-0.7.8 already added; this
tag exists so a greenfield install gets the whole current platform, since the
fleet-starter is bound to the CLI version and starter tags are immutable.

## v0.7.8

Starter-only portability cleanup; no CLI behavior change from v0.7.7:

- Keep the shared incident rules and notification policy provider-neutral.
  Provider overlays retain any legacy resource names required for upgrades.
- Keep customer rollout evidence, site names and account identifiers out of the
  product documentation, tests and public starter.

## v0.7.7

Starter-only corrections; no CLI behavior change from v0.7.6:

- Keep failed backup jobs visible when a provider-specific replacement backup
  freshness alert is not installed.
- Preserve independent managed-cluster health signals when the inventory
  exporter is unavailable; missing inventory alone is not proof of deletion.

## v0.7.6

- Add `bootstrap keycloak init --admin-console-only` for scoped Admin Console
  enrollment without changing existing users, passwords, roles or realm settings.
- The matching Fleet starter includes named Grafana-only operators, password
  onboarding without SMTP, grouped alerts with public Grafana links, and secure
  Slack/Opsgenie settings. Notification destinations start disabled.
- Standardize new Prometheus installations on a 1 GiB memory request and 4 GiB
  limit, separate expensive historical recording rules, and stop deleted managed
  clusters and worker pools from sustaining stale health alerts.

## v0.7.5

### Added

- **The scaffold seeds the platform ingress VIP.** A dual-homed managed control
  plane reaches `bao.` and `s3.<domain>` — the Envoy front door — over its infra
  NIC, and the control-plane security group previously allowed only etcd on
  2379. The kms-plugin sidecar's OpenBao login timed out, so the apiserver never
  became Ready and CAPI refused every worker. `init` now seeds
  `INFRA_ATTACHMENT_PLATFORM_INGRESS_VIP` where this cluster's front door is
  established and sits inside the injected routes, and says exactly which key to
  set where it cannot prove that itself. Set it to `none` to opt out.

### Fixed

- **A new database provisions in seconds and never reports itself Failed while
  it waits.** Creating a database showed a red "Failed" badge with
  `ReconciliationFailed` for its first 90 seconds — the engine's name-reservation
  window, reported through the error path. That window is now 10 seconds and
  shows as Provisioning. The only identity that can plant a claim under the
  engine's names is the tenant, in their own namespace, and leftovers from an
  unclean delete are already caught by the marker scan without any wait.

## v0.7.3

No CLI source change. This tag exists so a greenfield install gets the 0.7.1
and 0.7.2 platform fixes by default: the CLI pulls
`oci://ghcr.io/kube-dc/fleet-starter:<cli-version>`, and starter tags are
immutable, so shipping updated component pins requires a new pair. Installing
with this CLI lands a cluster on chart v0.7.3 rather than v0.7.0.

What the platform gained in between:

- **"Save a final snapshot before deleting" works.** The console asked the
  platform for the snapshot instead of creating the Job itself (0.7.1), and the
  pod classifier learned the chain that lets that snapshot actually reach etcd
  (0.7.2) — without which it was admitted but hung.
- **Cloud shell keeps working after upgrades.** 0.7.1 briefly pinned a
  cloud-shell image that was never built; 0.7.2 corrected it, and from 0.7.3 the
  kube-pod image is rebuilt with the CLI it claims to carry.

## v0.7.0

The CLI joins the platform version: from this release the CLI, the
fleet-starter it pulls, the chart and every image we ship carry the same
number. A v0.7.0 CLI installs a v0.7.0 cluster.

### Added

- **Break-glass recovery.** `bootstrap init` adopts a recovery kubeconfig on
  its own: it detects a cluster whose SSO is unusable, takes the break-glass
  path, and hands back a working admin context instead of leaving the operator
  to reconstruct one by hand.
- **Self-service sign-up.** `kube-dc bootstrap keycloak sso` configures the
  Keycloak realm so users can register themselves, with the flows, mappers and
  redirect rules the product expects.
- **Alert silences.** `kube-dc alerts silence`, `ack`, `silences` and
  `unsilence` speak to Alertmanager directly, so an operator can quiet a firing
  alert (or list and lift silences) without a Grafana session.
- **Cloudflare DNS-01.** A TLS mode that solves the ACME challenge through
  Cloudflare, next to the existing Route53 path, for clusters whose zone lives
  there.
- **Windows in the golden set.** Windows images are part of the default image
  set an install materialises, not an opt-in flag.
- **Install health checks.** `bootstrap` verifies seven properties that Flux
  reports as healthy but that can still be broken underneath, so a green Flux
  no longer hides a cluster that cannot serve tenants.

### Changed

- **The OIDC cutover runs during `init`.** It was a documented manual step
  after every install; every cluster created before this release predates it.
  The docs say so in one place now.
- **`init --mode=auto` is harder to misuse:** it records the provenance of what
  it read, checks the cluster identity it is about to touch, and asks for an
  acknowledgement before it acts — and it says why the automatic default was
  rejected when it is.
- **`MutablePVNodeAffinity` is on by default,** so local-path volumes can be
  repointed and nodes stay drainable.
- **RKE2 control planes get a real CPU floor.** etcd and kube-apiserver receive
  CPU shares that survive a busy node, the full control-plane request set is
  emitted, an existing request line is preserved rather than duplicated, a node
  is recognised by its own config, both YAML spellings are captured, `--force`
  wins, and an inherited override no longer leaks into a new install.

### Fixed

- `--domain` accepts a private zone whose last label starts with a letter and
  contains digits or interior hyphens (for example `kubedc.corp-dc01`), while
  still rejecting URLs, paths and dotted IPs.
- Break-glass automation no longer risks leaking the credentials it handles.
- `EXT_NET_MGMT_SNAT_IP` is derived before the placeholder scan, so a greenfield
  install stops failing on its own placeholder.
- Seven defects in the OIDC cutover automation, found by review before it ran
  anywhere.
- ext4 write barriers are re-enabled on CloudSigma root disks — the `nobarrier`
  default is the cause of the filesystem-corruption class seen on that platform.
- The tenant-egress acceptance probe survives a floating VIP and a slow exec,
  and it verifies that something actually owns the tenant egress gateway.

## v0.6.3 and earlier

See the release notes of each tag on GitHub.
