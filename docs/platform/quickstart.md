# Quickstart: install Kube-DC on three servers

Use this guide to install Kube-DC on three servers and verify that you
can sign in. Replace the example addresses, disk names and repository
settings with your own. Check the result of each phase before continuing.

:::info Which installation page do I need?
Three pages, three jobs. Read them in this order only if you need all three.

| Page | Answers | Read it when |
|---|---|---|
| **[Quickstart](quickstart.md)** | *What do I type?* | You are installing for the first time. One linear path, one topology, one config file, a checkpoint per phase. |
| **[Installation overview](installation-overview.md)** | *What am I choosing, and what will it change?* | Before the quickstart, to pick a topology and understand the network model and what Flux installs. Concepts, not copy-paste. |
| **[Installation guide](installation-guide.md)** | *What are all the options, and what if it goes wrong?* | For alternative topologies, the manual RKE2 fallback, per-flag reference, day-2 migrations, and recovery. |

All three describe the **same installer**. Where they overlap, follow the
Quickstart: it is the tested path. A CLI test checks that the command and
long flags of every line that starts with `kube-dc` on these three pages exist
in the CLI. The same test
checks a few key names in the Quickstart example config. It does not check
values or results.
:::

**Time:** ~60 minutes after the servers exist. Most of it is waiting for Flux.

:::info What you end up with
A three-node management cluster running the Kube-DC platform: the web console,
tenant Organizations and Projects, VM support (KubeVirt), managed Kubernetes
clusters, object storage (Ceph), and per-tenant observability.

All three nodes are control-plane **and** schedulable. This path adds no
separate workers, and that is deliberate: three nodes is the smallest shape with
etcd quorum, and tenant workloads run on the same nodes. Adding dedicated
workers later is capacity and failure-domain work, covered in the
[Installation guide](installation-guide.md).

The control plane is HA (three etcd members). The **front door is not**: with
`INGRESS_ADDRESS_LAYER=none` the public address belongs to one node, so losing
that node removes external access until DNS or the address moves. A MetalLB VIP
is how you fix that, and it is the recommended shape. See the guide's
address-layer section.

Either way the data plane is the same: Envoy runs on the host network on the nodes
labelled `kube-dc.com/ingress`, binding their `:80`/`:443` directly, so it sees the
real client address. `init` applies that label itself; you do not label nodes by
hand. With a MetalLB VIP the address then follows a node that has a *ready* Envoy,
which is what makes the front door survive both a node loss and a rolling update.
:::

---

## 0. Prerequisites worksheet

Fill this in **before** you start. Every value is used by a command below, and
two of them (the domain and the addresses) are painful to change afterwards.

| # | Value | Example | Notes |
|---|---|---|---|
| 1 | Three servers, Ubuntu 26.04 | None | See the floors below. For servers without an OS, see [Provision bare-metal servers with a Metal3 bastion](provision-bare-metal-servers-metal3.md) |
| 2 | Domain you control | `dc.example.com` | Wildcard DNS must point at #4 |
| 3 | Node internal IPs | `192.168.0.11-13` | Stable, same L2, used for etcd |
| 4 | Public address for the front door | `203.0.113.10` | Where `*.dc.example.com` resolves |
| 5 | Admin email | `ops@example.com` | Used for ACME registration |
| 6 | GitHub owner + repo name | `my-org`, `my-kube-dc-fleet` | An **empty, private** repo. `init` creates it if it does not exist. This page uses GitHub |
| 7 | Storage devices for Ceph | `/dev/nvme1n1` per node | Use dedicated empty raw disks. Ceph takes ownership of them |
| 8 | Cloud VLAN id + NIC | `200`, `eth1` | For tenant networking |
| 9 | SSH user with passwordless sudo | `ubuntu` | Must already exist on all three servers. `root` also works |
| 10 | Local fleet checkout path | `~/kube-dc-fleet` | Writable on your workstation; every later command needs it |
| 11 | First Project's CIDR | `10.90.0.0/16` | Optional. Omit it to let the controller allocate a block from the Project CIDR pool. If you set it, it must not overlap #3, the pod/service CIDRs, or another Project |

:::note GitHub on this page
This page uses GitHub. `bootstrap init` also works with GitLab, including a
self-managed GitLab. Pass `--provider=gitlab`, and add `--provider-host <host>`
for a self-managed host, where `<host>` is the GitLab hostname. A GitLab
installation needs `glab`, signed in with `glab auth login --hostname <host>`.
`doctor` probes `gh` only, so it does not check `glab`. For the flags, see
[Run kube-dc bootstrap init](installation-guide.md#33-run-kube-dc-bootstrap-init)
in the Installation guide.
:::

Export the two paths now. Later steps use them, and one of them is how every
command after `init` finds your fleet:

```bash
export KUBE_DC_FLEET="$HOME/kube-dc-fleet"       # worksheet #10
export KUBE_DC_SSH_USER=ubuntu                   # worksheet #9
```

**Per-server floors.** Below these the platform converges and then fails to run
workloads:

| Resource | Minimum | Why |
|---|---|---|
| CPU | 12 cores | Platform + reconcile churn |
| RAM | 32 GiB | 27 GiB usable after reservations |
| Root disk | 100 GB | Images and container layers |
| Ceph disk | 1 raw device, ≥100 GB | Must have **no** filesystem or old Ceph signature |
| `/dev/kvm` | present | Required for VMs and managed clusters |

**Outbound network.** The nodes and your workstation need HTTPS egress to:
`get.rke2.io`, `ghcr.io`, `docker.io` / `registry-1.docker.io`, `quay.io`,
`registry.k8s.io`, your Git provider, and Let's Encrypt. NTP matters too: a clock skew
of more than a few minutes fails TLS in confusing ways.

**Between nodes:** `6443`, `9345`, `2379-2380`, `10250`, plus Geneve/VXLAN for
the CNI. **From the internet:** `80` and `443` to #4, and `6443` if you want
`kubectl` from outside.

---

## 1. Prepare your workstation

Everything below runs from one machine that can SSH to all three servers **and**
reach the cluster API over HTTPS. A jump host works for SSH, but note that
`ProxyJump` tunnels SSH only. Phase 3 needs independent HTTPS access to
`kube-api.<your-domain>:6443`.

```bash
# 1. Install the CLI at a PINNED version, with its checksum verified.
#    Do not use `latest`: an install you cannot reproduce is an install you
#    cannot support.
KUBE_DC_INSTALL_VERSION=vX.Y.Z          # the release you were given (latest: github.com/kube-dc/kube-dc-public/releases; the matching fleet-starter tag is published with it)
asset=kube-dc_linux_amd64
tmp="$(mktemp -d)"
curl -fSL "https://github.com/kube-dc/kube-dc-public/releases/download/${KUBE_DC_INSTALL_VERSION}/${asset}" -o "${tmp}/${asset}"
curl -fSL "https://github.com/kube-dc/kube-dc-public/releases/download/${KUBE_DC_INSTALL_VERSION}/checksums.txt" -o "${tmp}/checksums.txt"
( cd "${tmp}" && grep " ${asset}$" checksums.txt | sha256sum -c - )
sudo install -m 0755 "${tmp}/${asset}" /usr/local/bin/kube-dc && rm -rf "${tmp}" && hash -r
kube-dc version

# 2. Install the other tools the CLI drives. On Ubuntu/Debian:
#    init runs the fleet scaffold with Python 3 and PyYAML (python3-yaml).
sudo apt-get update && sudo apt-get install -y git curl openssh-client jq python3 python3-yaml
#    kubectl, flux, sops, age, kustomize, helm and yq: use your usual method, or
#    see the Installation Guide §1.5. `kube-dc bootstrap install-prereqs` can do
#    it, but only AFTER a fleet checkout exists (it runs a script from the fleet),
#    so it is not usable at this point on a clean machine.

# 3. Authenticate to GitHub. A HARD requirement, not a warning. Flux bootstrap
#    creates a repo and a deploy key; without these scopes it fails AFTER the
#    cluster is already running.
gh auth login --scopes repo,workflow

# 4. Confirm the workstation is ready
kube-dc bootstrap doctor
```

`doctor` must show no **blockers**. It probes python3 (with PyYAML), kubectl,
flux, sops, age, git, gh, ssh, and bao. It does **not** verify helm, kustomize, or yq, so a green
doctor is not proof those exist. A missing local `bao` is expected and
informational: the CLI runs OpenBao commands inside the cluster, never on your
machine.

:::tip A browser matters later
`kube-dc login` uses a browser redirect to `localhost`. If you run it on a
headless bastion, the redirect lands on the bastion's loopback, not your laptop.
Plan to run the login step on a machine with a browser. The
client-certificate kubeconfig from step 3 works headless and needs no browser.
:::

---

## 2. Point DNS at the cluster

Create these records **now**. ACME certificate issuance in Phase 4 needs them,
and DNS propagation is the most common reason a first install stalls.

| Record | Type | Value |
|---|---|---|
| `*.dc.example.com` | A | `203.0.113.10` (worksheet #4) |
| `dc.example.com` | A | `203.0.113.10` |

```bash
dig +short console.dc.example.com     # must return your #4 address
dig +short kube-api.dc.example.com    # same
```

Both must answer before you continue.

---

## 3. Build the management cluster

Run these **in order**, waiting for each to finish. The first node initialises
the cluster; the other two join it.

:::note First SSH contact
Host-key checking is strict by default, so the very first connection to a new
server is refused until its key is known. Either enrol the keys after verifying
them out of band (`ssh-keyscan -H <host> >> ~/.ssh/known_hosts`), or add
`--ssh-accept-new-host-keys` to the three commands below to trust them on first
sight. A key that later *changes* is always refused, whichever you pick.
:::

```bash
# The same patched Kubernetes release on every node. The default of CLI v0.9.36
# and earlier, 1.35.9, has known vulnerabilities (Installation Guide §2.0).
RKE2_VERSION=v1.35.12+rke2r1

# First control-plane node. Review with --dry-run first if you like.
kube-dc bootstrap install dc1-master-1 \
  --rke2-version "$RKE2_VERSION" \
  --ssh-host "$KUBE_DC_SSH_USER@192.168.0.11" \
  --name dc1-master-1 \
  --domain dc.example.com \
  --preset cloud-vlan \
  --node-ip 192.168.0.11 \
  --external-ip 203.0.113.10

# Second and third control-plane nodes. --domain and --preset must MATCH the
# first node, or the API certificate SANs diverge between control planes.
kube-dc bootstrap install dc1-master-2 \
  --rke2-version "$RKE2_VERSION" \
  --ssh-host "$KUBE_DC_SSH_USER@192.168.0.12" --name dc1-master-2 \
  --join-server "$KUBE_DC_SSH_USER@192.168.0.11" --role server \
  --domain dc.example.com --preset cloud-vlan --node-ip 192.168.0.12

kube-dc bootstrap install dc1-master-3 \
  --rke2-version "$RKE2_VERSION" \
  --ssh-host "$KUBE_DC_SSH_USER@192.168.0.13" --name dc1-master-3 \
  --join-server "$KUBE_DC_SSH_USER@192.168.0.11" --role server \
  --domain dc.example.com --preset cloud-vlan --node-ip 192.168.0.13
```

Always pass `--node-ip` explicitly on multihomed servers. Left out, the
installer guesses from the default route, which is not necessarily the address
you want carrying etcd. `--join-server` takes an **SSH endpoint**. The join
token and the control-plane IP are read from that node over SSH.

Then pull an admin kubeconfig to your workstation:

```bash
kube-dc bootstrap fetch-kubeconfig dc1 \
  --ssh-host "$KUBE_DC_SSH_USER@192.168.0.11" \
  --domain dc.example.com \
  --set-current
```

**Checkpoint. Do not continue until both pass:**

```bash
kubectl get --raw=/readyz             # ok
kubectl get nodes                     # 3 nodes REGISTERED
```

:::note `NotReady` here is correct. Do not wait for Ready
RKE2 is installed with `cni: none` on purpose; Kube-OVN arrives with Flux in
step 4. Until then every node reports `NotReady` with
`container runtime network not ready`, and that is the expected state. What
matters at this checkpoint is that all three nodes are **registered** and the
API answers `/readyz`. They turn `Ready` during step 4.
:::

---

## 4. Install the platform

If tenants need remote access to private workloads, [plan VPN access](installation-vpn.md) and add `--vpn` to the `bootstrap init` command. Leave it out to keep VPN disabled.

The installer generates the Fleet configuration for the platform, including
Rook Ceph, system buckets and the S3 endpoint. Use your worksheet values
in `dc1.env`. Set `KUBE_DC_INIT_REPO` to the same local directory as
`KUBE_DC_FLEET`. Verify the SSH host keys for all three nodes before you
apply the plan. The installer uses each connection to check the selected
disk. For a storage array or several disks per server, see
[Plan the storage layout](installation-storage-layout.md).

```bash
cat > dc1.env <<'EOF'
# --- Orchestration: how init should run. These keep the KUBE_DC_INIT_ prefix.
KUBE_DC_INIT_MODE=install
KUBE_DC_INIT_INSTALLATION_KIND=kube-dc
KUBE_DC_INIT_PRESET=cloud-vlan
# Map each Kubernetes node name to its verified SSH target.
KUBE_DC_INIT_SSH_HOST=ubuntu@192.168.0.11
KUBE_DC_INIT_PRIMARY_NODE=dc1-master-1
KUBE_DC_INIT_NODE_SSH_HOSTS=dc1-master-2=ubuntu@192.168.0.12,dc1-master-3=ubuntu@192.168.0.13
# GitOps target: a NEW, EMPTY, PRIVATE repository.
# Choose the local checkout explicitly so later commands use the same path.
# Without an explicit path the CLI uses KUBE_DC_FLEET or ~/.kube-dc/fleet.
KUBE_DC_INIT_FLEET_MODE=new-repo
KUBE_DC_INIT_PROVIDER=github
KUBE_DC_INIT_GITHUB_OWNER=my-org
KUBE_DC_INIT_GITHUB_REPO=my-kube-dc-fleet
KUBE_DC_INIT_REPO=/home/ubuntu/kube-dc-fleet

# --- Cluster identity. These are PLAIN keys, with NO prefix.
CLUSTER_NAME=dc1
DOMAIN=dc.example.com
NODE_EXTERNAL_IP=203.0.113.10
EMAIL=ops@example.com

# --- Tenant networking
EXT_NET_VLAN_ID=200
EXT_NET_INTERFACE=eth1
KUBE_OVN_MASTER_NODES=192.168.0.11,192.168.0.12,192.168.0.13
KUBE_OVN_GW_NODES=dc1-master-1,dc1-master-2,dc1-master-3

# --- Front door: who owns the address your users dial.
#   none        clients reach the ingress nodes' own IPs; no MetalLB installed
#   metallb-l2  a floating VIP announced by ARP (needs a spare address, and
#               METALLB_FLOATING_IP + METALLB_INTERFACE)
# Start with none: it needs nothing from your network and always comes up.
# A reserved address is NOT assumed to be your front door, so if you set
# METALLB_FLOATING_IP you MUST also state the layer or init refuses.
INGRESS_ADDRESS_LAYER=none

# --- Object storage: one empty raw device per node for Ceph
OBJECT_STORAGE_MODE=rook-ceph-multi-node
EOF

# Review the plan first. No cluster or fleet mutation: a local consent
# marker is written under ~/.kube-dc/init-state/.
kube-dc bootstrap init --config dc1.env \
  --ceph-node dc1-master-1=/dev/nvme1n1 \
  --ceph-node dc1-master-2=/dev/nvme1n1 \
  --ceph-node dc1-master-3=/dev/nvme1n1 \
  --dry-run
```

Check **Front door** for the entry address and ingress nodes. Read the
**Managed services** line and warnings. If the catalog is off, check
[storage requirements](managed-services-enable.md) before you proceed.

Compare each `--ceph-node` argument with the disk inventory on that host.
The plan summary can omit device names. Confirm every selected disk is empty
and dedicated to Ceph before you apply the same command.

```bash
# Same command, --yes instead of --dry-run
kube-dc bootstrap init --config dc1.env \
  --ceph-node dc1-master-1=/dev/nvme1n1 \
  --ceph-node dc1-master-2=/dev/nvme1n1 \
  --ceph-node dc1-master-3=/dev/nvme1n1 \
  --yes
```

This takes 20-40 minutes. It commits the fleet repo, bootstraps Flux, and waits
for reconciliation.

:::warning Two secrets you must back up yourself
Neither is recoverable by anything in the product, and both live inside the
cluster or repo you are protecting, so copy them somewhere else.

- **The age private key.** `init` generates it and prints its PATH (the key
  itself is not echoed). Copy that file off this machine. Without it nobody can
  decrypt the fleet's secrets.
- **The OpenBao recovery shares.** These stay in the SOPS-encrypted fleet copy
  by default, which is fine for day-to-day but circular for a full outage: you
  would need the age key to read them. For an independent plaintext copy, add
  `--openbao-shares-out ~/dc1-openbao-shares.yaml` to the command above and
  store that file securely, NEVER inside a Git tree.
:::

**Checkpoint:**

```bash
flux get kustomizations              # all Ready=True
kubectl -n kube-dc get pods          # manager, backend, frontend Running
```

---

## 5. Confirm logins can work

**`bootstrap init` now does this for you.** RKE2 starts with certificate-only
authentication, because the OIDC webhook does not exist until Flux brings it up.
Until the API server is pointed at that webhook, every Keycloak token is
rejected. The console then cannot manage Organizations, tenant `kubectl` fails,
and two operators fail, while the cluster looks healthy. `init`
therefore wires the API servers as its last finalize step, once Flux has brought
`infra-core` up and the webhook kubeconfig exists. Watch for the
`Wire apiservers to OIDC` milestone.

Run it by hand when `init` reported the step deferred, when you installed with
`--no-oidc-cutover` or `--no-ssh` (which also skips it, since the cutover needs
SSH to the nodes), or on a cluster installed by a CLI older than v0.6:

```bash
kube-dc bootstrap oidc-cutover --ssh-user "$KUBE_DC_SSH_USER" --dry-run   # review
kube-dc bootstrap oidc-cutover --ssh-user "$KUBE_DC_SSH_USER"             # apply
```

It finds the control-plane nodes itself, wires them one at a time, and waits for
each API server to come back before touching the next. It is safe to re-run: a
node already wired is skipped, not restarted.

It refuses to run unless it can reach **every** control-plane node. That is
deliberate, because a half-wired cluster returns *intermittent* 401s: `kubectl`
load-balances across API servers and only some of them accept the token. That
symptom looks like a Keycloak or clock problem and wastes hours.

The command takes no cluster name. It acts on whatever your current kubeconfig
points at. Check that first if you have more than one cluster.

Either way, verify:

```bash
kube-dc bootstrap accept <cluster> --domain <domain>   # identity/oidc-cutover must PASS
```

---

## 6. Get API access

Three different ways in, for three different purposes. Set up the first two now
and the third before you need it.

### a. operator, certificate-based: works without OIDC

This is what step 3 already gave you: a cluster-admin kubeconfig using a client
certificate, independent of Keycloak. Keep it. It is how you fix the cluster when
identity itself is broken, and it needs no browser.

```bash
kubectl get nodes
```

### b. operator, OIDC: the day-to-day path

Named accounts, audited, and revocable in Keycloak. Requires membership of the
`admin` group in the master realm; RBAC maps that to `cluster-admin`.

```bash
kube-dc bootstrap kubeconfig dc1 --repo "$KUBE_DC_FLEET"   # writes an OIDC exec-plugin context
kube-dc login --domain dc.example.com --admin
kubectl auth whoami
```

### c. tenant users

Do this **after** step 7 creates an Organization and a Project. Before that
there is nothing for a tenant token to grant.

```bash
kube-dc login --domain dc.example.com --org acme
kubectl get pods
```

:::warning An Organization alone produces no kubectl access
Tenant contexts are created per **Project**. An Organization with no Project
yields a token with no namespaces, so `kube-dc login` authenticates, writes zero
contexts, prints "Kubeconfig updated", and exits successfully, while `kubectl`
has nothing to talk to. Create at least one Project (step 7) before testing
tenant login.
:::

### Adopt break-glass credentials now

A long-lived, SOPS-encrypted, cluster-admin token committed to your fleet repo.
It must be created **while your certificate access still works**; if you wait
until identity is broken it is too late to make one.

```bash
kube-dc bootstrap break-glass adopt dc1 --repo "$KUBE_DC_FLEET"
cd "$KUBE_DC_FLEET" && git add -A && git commit -m "break-glass for dc1" && git push

# Later, when you need it:
#   kube-dc bootstrap break-glass use dc1 --repo "$KUBE_DC_FLEET"
#   kube-dc bootstrap break-glass status dc1 --repo "$KUBE_DC_FLEET"
```

### Which API endpoint do tenants' controllers use?

`MANAGEMENT_API_MODE` decides how platform controllers running **inside tenant
namespaces** (managed-K8s CCM/CSI, CloudNativePG, the cloud shell, the
cluster-autoscaler) reach the management API. It does **not** affect your or
your tenants' `kubectl`, which always uses `kube-api.<domain>:6443`.

Leave it at the default **`auto`**. The installer resolves it per topology:

- **`service`** whenever dual-homing is enabled and the cluster has a canonical
  `K8S_SERVICE_IP` inside `SVC_CIDR` (the normal case). Tenant controllers reach
  the apiserver's own in-cluster ClusterIP over the dual-home infra NIC. A
  `/32` route the platform injects into the pods that earn the
  `management-api-client` role. This is the only path that works when tenant
  networks are isolated from the outside, which they are on any private or
  single-ingress cluster.
- **`external`** only where a tenant-routable external endpoint genuinely
  exists. **Do not assume your workstation's reachability proves this.**
  `kubectl` from your laptop and a pod inside a tenant VPC are different routing
  domains. A tenant VPC is OVN-isolated from the node/service networks and often
  from the internet, so `kube-api.<domain>:6443` being reachable from outside
  says nothing about whether a tenant pod can reach it. Choosing `external` on a
  private cluster leaves every in-tenant controller with no route to the API
  (CNPG bootstrap hangs, managed-cluster CSI and CCM fail), and silently, because
  nothing else breaks.

Set it explicitly only to override the automatic choice.

---

## 7. Create the first tenant and verify

An Organization lives in a namespace named after **itself**, not in `kube-dc`,
and a Project's `cidrBlock` is optional (worksheet #11). Without it, the
controller allocates a block from the Project CIDR pool.

```bash
kubectl create namespace acme

kubectl apply -f - <<'EOF'
apiVersion: kube-dc.com/v1
kind: Organization
metadata:
  name: acme
  namespace: acme
spec:
  description: First tenant
  email: admin@acme.example.com
---
apiVersion: kube-dc.com/v1
kind: Project
metadata:
  name: web
  namespace: acme
spec:
  # Optional. Omit it to let the controller allocate a block. If you set it,
  # it must not overlap your node network, the pod/service CIDRs, or another
  # Project: each Project is its own VPC subnet.
  cidrBlock: 10.90.0.0/16
  egressNetworkType: cloud
EOF

kubectl get organization acme -n acme         # Ready
kubectl get project web -n acme               # Ready
```

**Final acceptance.** One command checks the wiring that is machine-checkable:

```bash
kube-dc bootstrap accept dc1 --repo "$KUBE_DC_FLEET" --domain dc.example.com
```

It reports one of three states, and only the last means finished:

| State | Meaning | Exit |
|---|---|---|
| `reconciling` | Flux has not settled. Wait and re-run | 2 |
| `converged` | Components are up but something a user would hit is broken | 1 |
| `usable` | Identity works, the front door is trusted, tenancy is installed | 0 |

The check worth knowing about is `identity/oidc-cutover`: it reads the flags every
`kube-apiserver` is **actually running with**, so it catches a cutover that never
ran, and, more importantly, a *partial* one, whose symptom is intermittent 401s
that look like a Keycloak or clock problem.

:::note What `usable` does and does not prove
It proves the wiring: Flux settled, nodes and control planes present, every
apiserver calling the OIDC webhook, the console answering over a trusted
certificate, and the tenancy CRDs installed.

It does **not** authenticate a real token, create an Organization or Project, or
check Ceph health. So `usable` means "nothing known-broken stands between a user
and this cluster". The following tests are what confirm they can use it.
Run them.
:::

Then confirm what only a real login can:

```bash
# 1. Front door serves a valid, publicly-trusted certificate (no -k)
curl -sSI https://console.dc.example.com | head -1

# 2. OIDC authenticates. This is what the cutover bought you
kube-dc login --domain dc.example.com --admin && kubectl auth whoami

# 3. A tenant gets a working, correctly-scoped context
kube-dc login --domain dc.example.com --org acme
kubectl auth can-i create pods                # yes, in their Project
kubectl auth can-i get nodes                  # NO: tenants are namespaced

# 4. Storage is real
kubectl get cephcluster -n rook-ceph          # HEALTH_OK
```

Then log into `https://console.dc.example.com` as the admin.

---

## If something goes wrong

Which phases are safe to re-run:

| Interrupted at | Re-run safe? | What to do |
|---|---|---|
| Workstation prep, DNS | Yes | Re-run freely |
| `bootstrap install` (RKE2) | Yes | Re-runs skip an already-active node. It now fails loudly if the service or API server never came up, instead of printing success |
| `fetch-kubeconfig` | Yes | Atomic merge |
| `bootstrap init` before it pushed | Inspect first | It commits locally and *then* pushes, so a kill in between leaves a clean local commit. `git -C "$KUBE_DC_FLEET" log -1`; a re-run pushes HEAD |
| `bootstrap init` after it pushed | Fix forward | Do **not** delete the repo. Fix the cause and re-run; it resumes |
| `init` killed mid-scaffold | Inspect first | Untracked files in the fleet repo trip the clean-tree gate. Inspect them, then remove or commit them |
| `oidc-cutover` (standalone, or `init`'s finalize step) | Yes | Finished nodes are skipped; a node whose config was patched but whose running apiserver lacks the flag is finished, not counted done. `--rollback` undoes it |
| Ceph disk allocation | **No** | Verify each selected device on its host before you apply the plan |

Two things that are **not** convergence: changing `init` arguments against an
existing overlay does not re-apply most of them (edit the fleet repo instead),
and `bootstrap install --force` rewrites a node's RKE2 config (it now preserves
your API-server flags, including the OIDC cutover, but still restarts the node).

For anything else, start with:

```bash
kube-dc bootstrap status dc1 --repo "$KUBE_DC_FLEET"   # per-cluster deep view
flux get kustomizations             # what is not Ready, and why
```

and see [Troubleshooting](cluster-cli-troubleshooting.md) plus the
[Installation guide](installation-guide.md#troubleshooting).
