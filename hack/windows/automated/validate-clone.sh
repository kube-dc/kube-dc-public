#!/usr/bin/env bash
# validate-clone.sh — the Windows golden RELEASE GATE (codex review task #4).
#
# Clones the published windows golden the way a tenant's VM is made (VolumeSnapshot
# -> PVC restore -> VM) and verifies the boot contract, on two clones one after the other.
# Promotion of a new golden MUST NOT proceed unless this exits 0.
#
# Checks: the root clone binds, the agent reports Windows, the injected SSH
# key signs in to the requested hostname, an evaluation copy has started its own
# period, and the per-VM password opens an authenticated RDP desktop on that guest.
# The second clone must also have another SSH host key than the first.
# The clone needs the Internet: Windows activates at Microsoft's servers.
#
# Usage:
#   ./validate-clone.sh <namespace> <snapshot-name> [timeout-minutes]
#   The namespace holds the snapshot of the golden and is on the cluster's default
#   network, for example golden-images-build. A Project does not work: this script
#   reaches the guest through KubeVirt's API server, which has no way into the
#   network of a Project.
#   The timeout (default 45) is for each clone.
#   Cleans up on exit unless KEEP=1. Set EXPECTED_VOLUME_MODE=Filesystem
#   when qualifying a Filesystem/RWO profile. The default is Block/RWX.
#   STORAGE_CLASS is the clone's StorageClass (default rbd-vm).
#   GATE_PROFILE=server boots the clone the way the console boots the
#   windows-server-2022 and -2025 catalog entries: persistent EFI without Secure Boot, the
#   console's Hyper-V set, no SMM and no TPM. The default profile is Windows 11's.
#   Requires kubectl, virtctl, Python 3, OpenSSH, FreeRDP 3, Xvfb, and xauth.
set -euo pipefail
NS="${1:?usage: validate-clone.sh <namespace> <snapshot> [timeout-min]}"
SNAP="${2:?Windows candidate snapshot name required}"
TIMEOUT_MIN="${3:-45}"
for tool in kubectl virtctl python3 numfmt ssh ssh-keygen xfreerdp3 xvfb-run Xvfb xauth setsid iconv; do
  command -v "$tool" >/dev/null || { echo "Required tool unavailable: $tool" >&2; exit 2; }
done
case "$(kubectl get namespace "$NS" -o jsonpath='{.metadata.labels}')" in
  *'"kube-dc.com/project":'*)
    echo "$NS is a Project. Its network cannot be reached from KubeVirt's API server; use a namespace on the default network, for example golden-images-build." >&2
    exit 2 ;;
esac
RUN_ID=$(python3 -c 'import secrets; print(secrets.token_hex(16))')
VM="win-gate-${RUN_ID:0:6}"
KEEP="${KEEP:-0}"
STORAGE_CLASS="${STORAGE_CLASS:-rbd-vm}"
case "${GATE_PROFILE:-client}" in
  client)
    DOMAIN_BOOT="firmware: { bootloader: { efi: { secureBoot: true } } }
        features:
          smm: { enabled: true }
          acpi: {}
          hyperv: { relaxed: {}, vapic: {}, spinlocks: { spinlocks: 8191 } }"
    DOMAIN_TPM="tpm: {}" ;;
  server)
    # Keep in step with ui/backend/controllers/create-vm/vms.js (FIRMWARE_TYPE efi,
    # FEATURES hyperv,acpi,apic).
    DOMAIN_BOOT="firmware: { bootloader: { efi: { persistent: true, secureBoot: false } } }
        features:
          acpi: {}
          apic: {}
          hyperv: { frequencies: {}, relaxed: {}, reset: {}, runtime: {}, spinlocks: { spinlocks: 8191 }, synic: {}, vapic: {}, vpindex: {} }"
    DOMAIN_TPM="" ;;
  *) echo "GATE_PROFILE must be client or server" >&2; exit 2 ;;
esac
PF=""
RDP_PF=""
RDP_PID=""
# Guest memory for the gate VM. Default 8Gi = the catalog minMemory for the
# Windows golden; lower it (MEM=6Gi) to fit a constrained org quota — the boot
# contract this gate checks is unaffected well above Win11's 4Gi floor.
MEM="${MEM:-8Gi}"
# A REAL, EPHEMERAL keypair — not a syntactically-valid dummy. PHASE 3 proves
# provisioning by logging in with it, which is the only assertion that cannot be
# faked by a machine that merely booted. The old dummy key could be installed but
# never used, so the gate had to infer provisioning from guestOSInfo.hostname —
# and that field is NOT reliably populated: on 2026-08-10 a stage clone reported
# prettyName but an empty hostname for its entire life, while an otherwise
# identical cloud clone reported one. An assertion built on it produces spurious
# failures, which is worse than no assertion.
# The account that the image's Cloudbase-Init gives the metadata's keys to (bootstrap.ps1).
GATE_USER=kube-dc
GATE_KEYDIR=$(mktemp -d -t kubedc-gate-XXXXXX)
# Trap FIRST. The snapshot/size preflight below can exit, and until the trap exists
# that leaks a private key into /tmp (codex finding 6).
trap 'rm -rf "$GATE_KEYDIR" 2>/dev/null || true; kill ${PF:-} 2>/dev/null || true' EXIT
ssh-keygen -q -t ed25519 -N '' -C kube-dc-gate -f "$GATE_KEYDIR/id" </dev/null
GATE_KEY=$(cat "$GATE_KEYDIR/id.pub")
GATE_PASSWORD=$(python3 -c 'import secrets; print("aA1!" + secrets.token_urlsafe(27))')
# The catalog pins minMemory=8G for the Windows golden. Running the gate below
# that is NOT a valid certification: a 2026-07-31 run at MEM=6Gi failed with the
# guest agent never connecting inside 25m, while the SAME golden passed at 8Gi.
# Under-spec runs are allowed (constrained quota) but never count as a pass.
MEM_BYTES=$(numfmt --from=auto -- "$MEM" 2>/dev/null || true)
QUALIFIED_MEMORY=0
if [ -n "$MEM_BYTES" ] && [ "$MEM_BYTES" -ge 8589934592 ]; then
  QUALIFIED_MEMORY=1
else
  echo "[gate] MEM=$MEM can be used for diagnostics. Certification requires at least 8Gi."
fi

# A new line first: PowerShell's error stream over SSH ends without one.
fail() { printf '\nGATE FAIL: %s\n' "$*" >&2; exit 1; }
note() { echo "[gate] $*"; }
# A random number could be a port that another program on this machine uses.
free_port() {
  python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'
}

kubectl -n "$NS" get volumesnapshot "$SNAP" -o jsonpath='{.status.readyToUse}' 2>/dev/null | grep -q true \
  || fail "seeded snapshot $NS/$SNAP not ReadyToUse"
# Clone size comes from the seeder's kube-dc.com/clone-min-size annotation — the
# authoritative source-volume size. status.restoreSize is ALWAYS empty on seeded
# snapshots (they bind to pre-provisioned static VSCs, which CSI never fills in),
# and a clone smaller than the source is rejected by Ceph.
SIZE=$(kubectl -n "$NS" get volumesnapshot "$SNAP" -o jsonpath='{.metadata.annotations.kube-dc\.com/clone-min-size}' 2>/dev/null || true)
[ -n "$SIZE" ] || SIZE=$(kubectl -n "$NS" get volumesnapshot "$SNAP" -o jsonpath='{.status.restoreSize}' 2>/dev/null || true)
[ -n "$SIZE" ] || fail "cannot determine clone size for $NS/$SNAP (no clone-min-size annotation, no restoreSize)"
VOLUME_MODE=$(kubectl -n "$NS" get volumesnapshot "$SNAP" -o jsonpath='{.metadata.labels.kube-dc\.com/golden-mode}')
case "$VOLUME_MODE" in
  Block) ACCESS_MODE=ReadWriteMany ;;
  Filesystem|"") VOLUME_MODE=Filesystem; ACCESS_MODE=ReadWriteOnce ;;
  *) fail "unsupported snapshot volume mode $VOLUME_MODE" ;;
esac
EXPECTED_VOLUME_MODE="${EXPECTED_VOLUME_MODE:-Block}"
[ "$VOLUME_MODE" = "$EXPECTED_VOLUME_MODE" ] || fail "snapshot $NS/$SNAP is $VOLUME_MODE, expected $EXPECTED_VOLUME_MODE"
note "snapshot ready, clone size=$SIZE, storage=$VOLUME_MODE/$ACCESS_MODE"

# Use an explicit request if the operator passed one for the two-vCPU gate VM.
CPU_RESOURCES=""
if [ -n "${QA_VM_CPU_REQUEST_M:-}" ]; then
  if ! [[ "$QA_VM_CPU_REQUEST_M" =~ ^[1-9][0-9]{0,3}$ ]] || [ "$QA_VM_CPU_REQUEST_M" -gt 2000 ]; then
    fail "QA_VM_CPU_REQUEST_M must be an integer from 1 to 2000 millicores"
  fi
  CPU_RESOURCES="resources: { requests: { cpu: '${QA_VM_CPU_REQUEST_M}m' } }"
fi

remove_fixture() {
  local kind="$1" name="$2" url="$3" object owner uid
  object=$(kubectl --request-timeout=10s -n "$NS" get "$kind" "$name" --ignore-not-found \
    -o 'jsonpath={.metadata.labels.kube-dc\.com/windows-gate-run}{" "}{.metadata.uid}') || return
  read -r owner uid <<< "$object"
  if [ "$owner" = "$RUN_ID" ] && [ -n "$uid" ]; then
    printf '{"apiVersion":"v1","kind":"DeleteOptions","preconditions":{"uid":"%s"}}' "$uid" \
      | kubectl --request-timeout=10s delete --raw "$url" -f - >/dev/null
  fi
}

cleanup() {
  if [ -n "$RDP_PID" ]; then
    kill -- "-$RDP_PID" 2>/dev/null || true
    wait "$RDP_PID" 2>/dev/null || true
  fi
  if [ -n "$RDP_PF" ]; then
    kill "$RDP_PF" 2>/dev/null || true
    wait "$RDP_PF" 2>/dev/null || true
  fi
  if [ -n "${PF:-}" ]; then
    kill "$PF" 2>/dev/null || true
    wait "$PF" 2>/dev/null || true
  fi
  rm -rf "$GATE_KEYDIR" 2>/dev/null || true
  [ "$KEEP" = "1" ] && { note "KEEP=1 — leaving $NS/$VM for inspection"; return; }
  remove_fixture virtualmachine "$VM" "/apis/kubevirt.io/v1/namespaces/$NS/virtualmachines/$VM" || note "Could not clean up virtual machine $NS/$VM"
  remove_fixture pvc "$VM-root" "/api/v1/namespaces/$NS/persistentvolumeclaims/$VM-root" || note "Could not clean up PVC $NS/$VM-root"
  remove_fixture secret "$VM-key" "/api/v1/namespaces/$NS/secrets/$VM-key" || note "Could not clean up Secret $NS/$VM-key"
  remove_fixture secret "$VM-password" "/api/v1/namespaces/$NS/secrets/$VM-password" || note "Could not clean up Secret $NS/$VM-password"
}
trap cleanup EXIT

note "creating clone PVC + VM $NS/$VM"
# Stop at the first conflict so the VM cannot attach another run's claim.
kubectl create -f - <<EOF
apiVersion: v1
kind: PersistentVolumeClaim
metadata: { name: $VM-root, namespace: $NS, labels: { kube-dc.com/windows-gate-run: "$RUN_ID" } }
spec:
  storageClassName: $STORAGE_CLASS
  accessModes: [$ACCESS_MODE]
  volumeMode: $VOLUME_MODE
  dataSource: { kind: VolumeSnapshot, name: $SNAP, apiGroup: snapshot.storage.k8s.io }
  resources: { requests: { storage: $SIZE } }
EOF

# The gate key as a Secret, so the VM can reference it through the SAME mechanism a
# tenant VM uses (accessCredentials sshPublicKey + noCloud).
kubectl create -f - <<EOF
apiVersion: v1
kind: Secret
metadata: { name: $VM-key, namespace: $NS, labels: { kube-dc.com/windows-gate-run: "$RUN_ID" } }
type: Opaque
stringData:
  key: $GATE_KEY
EOF

# Match the product's separate QGA password credential. NoCloud continues to
# provision the account and SSH key while the guest agent supplies the password.
kubectl create -f - <<EOF
apiVersion: v1
kind: Secret
metadata: { name: $VM-password, namespace: $NS, labels: { kube-dc.com/windows-gate-run: "$RUN_ID" } }
type: Opaque
stringData:
  "$GATE_USER": "$GATE_PASSWORD"
EOF

# The two ways a key reaches a Windows VM. A VM with managed SSH has it in the NoCloud
# metadata only: the first clone. For other VMs the console also writes it into the user
# data: the second clone. With both in every clone, an image that ignores the metadata
# would pass.
USER_DATA_KEY=""
KEY_SOURCE="the NoCloud metadata only"
if [ -n "${FIRST_HOST_KEY:-}" ]; then
  USER_DATA_KEY="                  ssh_authorized_keys: [ \"$GATE_KEY\" ]"
  KEY_SOURCE="the metadata and the user data"
fi
note "this clone gets its SSH key from $KEY_SOURCE"

kubectl create -f - <<EOF
apiVersion: kubevirt.io/v1
kind: VirtualMachine
metadata: { name: $VM, namespace: $NS, labels: { kube-dc.com/windows-gate-run: "$RUN_ID" } }
spec:
  runStrategy: Always
  template:
    metadata:
      labels: { kubevirt.io/vm: $VM }
    spec:
      # What the manager and create-vm emit for Windows. Keys ride noCloud (KubeVirt
      # writes them into the NoCloud meta-data, which the golden's cloudbase-init
      # consumes via SetUserSSHPublicKeysPlugin); the qemuGuestAgent method is
      # Unix-only and must never come back for keys.
      accessCredentials:
        - sshPublicKey:
            source: { secret: { secretName: $VM-key } }
            propagationMethod: { noCloud: {} }
        - userPassword:
            source: { secret: { secretName: $VM-password } }
            propagationMethod: { qemuGuestAgent: {} }
      domain:
        cpu: { cores: 2 }
        $CPU_RESOURCES
        memory: { guest: $MEM }
        machine: { type: q35 }
        $DOMAIN_BOOT
        devices:
          $DOMAIN_TPM
          disks:
            - { name: rootdisk, disk: { bus: virtio } }
            - { name: cloudinitdisk, disk: { bus: virtio } }
          interfaces: [{ name: default, masquerade: {}, model: virtio }]
      networks: [{ name: default, pod: {} }]
      volumes:
        - name: rootdisk
          persistentVolumeClaim: { claimName: $VM-root }
        # PHASE 3 needs REAL provisioning input: without a NoCloud disk
        # cloudbase-init has nothing to consume and there is nothing to prove.
        # The account + key below are what PHASE 3 logs in with.
        - name: cloudinitdisk
          cloudInitNoCloud:
            userData: |
              #cloud-config
              users:
                - name: "$GATE_USER"
                  groups: Administrators
$USER_DATA_KEY
EOF

# clone speed: the PVC must bind fast (CoW clone, not a copy)
for i in $(seq 1 12); do
  PH=$(kubectl -n "$NS" get pvc "$VM-root" -o jsonpath='{.status.phase}' 2>/dev/null || true)
  [ "$PH" = "Bound" ] && break; sleep 5
done
if [ "${PH:-}" != "Bound" ]; then
  kubectl -n "$NS" get events --sort-by=.lastTimestamp 2>/dev/null | grep -E "$VM" | tail -3 >&2 || true
  fail "clone PVC not Bound after 60s — see events above (size contract / quota / provisioner)"
fi
note "clone PVC Bound (instant clone OK)"
PROFILE=$(kubectl -n "$NS" get pvc "$VM-root" -o 'jsonpath={.spec.volumeMode}/{.spec.accessModes[0]}')
[ "$PROFILE" = "$VOLUME_MODE/$ACCESS_MODE" ] || fail "bound PVC has wrong profile: $PROFILE"

# PHASE 1 — BOOT PROOF: RDP/SSH answering means Windows actually reached a
# running desktop with services up. Checked FIRST so an agent problem is never
# misreported as "Windows didn't boot" (the 2026-07-31 runs failed on the agent
# while RDP+SSH were open the whole time).

# virtctl port-forward tunnels through the API server to the VMI, so the gate needs
# no Pod of its own in the namespace.
probe_port() {   # 0 guest response, 1 no guest response, 2 failed to forward
  local port="$1" lport rc=1
  lport=$(free_port)
  command -v virtctl >/dev/null 2>&1 || return 2
  virtctl port-forward "vmi/$VM" -n "$NS" "${lport}:${port}" >/dev/null 2>&1 &
  PF=$!
  sleep 6
  if ! kill -0 "$PF" 2>/dev/null; then
    wait "$PF" 2>/dev/null || true
    PF=""
    return 2
  fi
  # A local listener can accept TCP before the tunnel can reach the guest.
  if timeout 10 python3 - "$lport" "$port" <<'PY'
import socket
import sys

try:
    connection = socket.create_connection(("127.0.0.1", int(sys.argv[1])), timeout=5)
except OSError:
    sys.exit(2)

try:
    with connection, connection.makefile("rb") as reply:
        if sys.argv[2] == "3389":
            # TPKT and X.224 Connection Request with RDP negotiation enabled.
            connection.sendall(bytes.fromhex("030000130ee000000000000100080003000000"))
            header = reply.read(4)
            size = int.from_bytes(header[2:4], "big")
            responded = False
            if header[:2] == b"\x03\x00" and size == 19:
                payload = reply.read(size - 4)
                responded = (
                    len(payload) == 15 and payload[:2] == b"\x0e\xd0"
                    and payload[7] == 0x02 and payload[9:11] == b"\x08\x00"
                    and int.from_bytes(payload[11:15], "little") in (1, 2)
                )
        else:
            responded = any(reply.readline(512).startswith(b"SSH-2.0-") for _ in range(5))
except OSError:
    responded = False

sys.exit(0 if responded else 1)
PY
  then rc=0; else rc=$?; fi
  kill "$PF" 2>/dev/null || true
  wait "$PF" 2>/dev/null || true
  PF=""
  case "$rc" in
    0|2) return "$rc" ;;
    *) return 1 ;;
  esac
}

DEADLINE=$(( $(date +%s) + TIMEOUT_MIN * 60 ))
IP=""; BOOTED=0; PROBE_OK=0
while [ "$(date +%s)" -lt "$DEADLINE" ]; do
  IP=$(kubectl -n "$NS" get vmi "$VM" -o jsonpath='{.status.interfaces[0].ipAddress}' 2>/dev/null || true)
  if [ -n "$IP" ]; then
    if probe_port 3389; then rc=0; else rc=$?; fi
    [ "$rc" -ne 2 ] && PROBE_OK=1
    [ "$rc" -eq 0 ] && { BOOTED=1; break; }
  fi
  sleep 20
done
if [ "$BOOTED" != "1" ]; then
  [ "$PROBE_OK" = "1" ] \
    || fail "Could not open an RDP forward to $NS/$VM. Check VM scheduling and port-forward access."
  fail "RDP did not respond within ${TIMEOUT_MIN}m on $IP. Check Windows setup and the guest RDP listener."
fi
note "BOOT OK — RDP 3389 answering on $IP"
if probe_port 22; then rc=0; else rc=$?; fi
case $rc in
  0) note "SSH 22 answering (OpenSSH present)" ;;
  1) note "Waiting for the guest SSH banner" ;;
  *) note "Could not open an SSH port-forward" ;;
esac

# PHASE 2 — AGENT: KubeVirt reports Windows guest information through
# qemu-guest-agent. Cloudbase-Init handles the Windows NoCloud SSH key.
AGENT=""
# DERIVE THE DEADLINE, DO NOT HARDCODE IT. This was a flat 300s measured from the
# moment RDP answered -- but RDP and sshd come up EARLY, while the machine is still
# on "Starting services" working through the specialize pass. On fast NVMe the agent
# beats that clock; on cloud's HDD-backed RBD it does not, and the gate reported
# "qemu-guest-agent never connected" for an image whose agent was perfectly fine.
# Proven on cloud 2026-08-27: the same artifact that passed on stage failed here, and
# AgentConnected went True shortly after the gate gave up.
#
# That is almost certainly the story behind the incumbent golden "passing once and
# never reproducing" -- a fixed timeout racing storage speed passes on a fast day and
# fails on a slow one, blaming the guest agent either way.
#
# Give the agent the same budget as every other phase, minus whatever boot already
# spent, with a floor so a nearly-exhausted TIMEOUT_MIN still gets a fair look.
AGENT_BUDGET=$(( TIMEOUT_MIN * 60 ))
AGENT_REMAINING=$(( DEADLINE - $(date +%s) ))
[ "$AGENT_REMAINING" -gt "$AGENT_BUDGET" ] && AGENT_REMAINING=$AGENT_BUDGET
[ "$AGENT_REMAINING" -lt 600 ] && AGENT_REMAINING=600
AGENT_DEADLINE=$(( $(date +%s) + AGENT_REMAINING ))
note "waiting up to $(( AGENT_REMAINING / 60 ))m for the guest agent (storage speed decides this, not the image)"
while [ "$(date +%s)" -lt "$AGENT_DEADLINE" ]; do
  AGENT=$(kubectl -n "$NS" get vmi "$VM" -o jsonpath='{.status.conditions[?(@.type=="AgentConnected")].status}' 2>/dev/null || true)
  [ "$AGENT" = "True" ] && break
  sleep 20
done
if [ "$AGENT" != "True" ]; then
  fail "Windows BOOTED (RDP open) but qemu-guest-agent never connected within $(( AGENT_REMAINING / 60 ))m. BEFORE blaming the image: RDP answers while the guest is still on 'Starting services', so on slow storage this can simply be too little time — check the VNC screenshot and re-run with a larger TIMEOUT_MIN. If the guest really is finished booting, then qemu-ga is missing or disabled in the golden (the automated bake installs it in FirstLogonCommands)."
fi
note "guest agent connected"
GUESTOS=""
# KubeVirt can publish AgentConnected before its next guest OS info poll.
for (( attempt = 0; attempt < 12; attempt++ )); do
  GUESTOS=$(kubectl -n "$NS" get vmi "$VM" -o jsonpath='{.status.guestOSInfo.prettyName}' 2>/dev/null || true)
  [ -n "$GUESTOS" ] && break
  sleep 5
done
echo "$GUESTOS" | grep -qi windows || fail "guestOSInfo not reporting Windows (agent API broken): '$GUESTOS'"
note "guestOSInfo: $GUESTOS"

# PHASE 3 — Cloudbase-Init installs the NoCloud key and assigns the VM's
# hostname. Allow its provisioning reboot, then check the guest services again.
GATE_SSH=(ssh -F /dev/null -i "$GATE_KEYDIR/id" -o PreferredAuthentications=publickey
  -o "UserKnownHostsFile=$GATE_KEYDIR/known_hosts" -o GlobalKnownHostsFile=/dev/null
  -o "HostKeyAlias=$VM" -o HostKeyAlgorithms=ssh-ed25519
  -o BatchMode=yes -o IdentitiesOnly=yes -o ConnectTimeout=10)
guest_ssh() {
  local port="$1" host_key_policy="$2"
  shift 2
  timeout 35 "${GATE_SSH[@]}" -o "StrictHostKeyChecking=$host_key_policy" -p "$port" "$GATE_LOGIN" "$@"
}

GATE_LOGIN="$GATE_USER@127.0.0.1"

note "PHASE 3 — provisioning: waiting for SSH login as $GATE_USER and hostname $VM"
GUEST_HOST=""
GUEST_READY=0
DEADLINE=$(( $(date +%s) + TIMEOUT_MIN * 60 ))
while [ "$(date +%s)" -lt "$DEADLINE" ]; do
  LPORT=$(free_port)
  virtctl port-forward "vmi/$VM" -n "$NS" "$LPORT:22" >/dev/null 2>&1 &
  PF=$!
  sleep 5
  if ! kill -0 "$PF" 2>/dev/null; then
    note "  port-forward failed to start — retrying"
    wait "$PF" 2>/dev/null || true
    PF=""
    sleep 20
    continue
  fi
  # Capture the first host key over the API relay to this fixture. Every
  # subsequent connection, including after the rename reboot, must match it.
  if reported_host=$(guest_ssh "$LPORT" accept-new hostname 2>/dev/null | tr -d '\r' | tr 'A-Z' 'a-z'); then
    GUEST_HOST="$reported_host"
  else
    reported_host=""
  fi
  kill "$PF" 2>/dev/null || true
  wait "$PF" 2>/dev/null || true
  PF=""
  # Cloudbase-Init can install the key before the reboot that sets the hostname.
  if [ "$reported_host" = "$VM" ]; then
    AGENT=$(kubectl -n "$NS" get vmi "$VM" -o jsonpath='{.status.conditions[?(@.type=="AgentConnected")].status}' 2>/dev/null || true)
    if [ "$AGENT" = "True" ] && probe_port 3389; then
      GUEST_READY=1
      break
    fi
  fi
  sleep 25
done
if [ "$GUEST_HOST" != "$VM" ]; then
  [ -z "$GUEST_HOST" ] \
    || fail "SSH key worked, but Windows reported hostname '$GUEST_HOST', expected '$VM'. Check Cloudbase-Init and its reboot."
  fail "SSH login as '$GATE_USER' with the key from $KEY_SOURCE could not be verified within ${TIMEOUT_MIN}m. Check Windows setup, Cloudbase-Init and the SSH port-forward."
fi
[ "$GUEST_READY" = 1 ] || fail "SSH and hostname passed, but RDP or the guest agent did not recover after provisioning."
[ "$QUALIFIED_MEMORY" = 1 ] || fail "The guest passed its checks with MEM=$MEM. Certification requires at least 8 GiB."
note "PROVISIONING OK — logged in as $GATE_USER with the key from $KEY_SOURCE and hostname $GUEST_HOST"
HOST_KEY=$(ssh-keygen -lf "$GATE_KEYDIR/known_hosts" | awk '{print $2}')
[ "$HOST_KEY" != "${FIRST_HOST_KEY:-}" ] || fail "both clones have the SSH host key $HOST_KEY. The image has to be sealed without one"
note "SSH host key $HOST_KEY"

# PHASE 4 — A protocol response alone proves neither password propagation nor
# the ability to open a desktop. Get the live RDP listener certificate over the
# pinned SSH connection and require an active RDP session for the fixture user.
note "PHASE 4 — signing in to RDP with the per-VM password"
kubectl -n "$NS" wait --for=condition=AccessCredentialsSynchronized=True --timeout=2m "vmi/$VM" \
  || fail "guest agent did not synchronize the per-VM password"
LPORT=$(free_port)
RDP_PORT=$(free_port)
virtctl port-forward "vmi/$VM" -n "$NS" "$LPORT:22" >/dev/null 2>&1 &
PF=$!
sleep 5
kill -0 "$PF" 2>/dev/null || fail "could not open the pinned SSH forward"

# Windows shuts an evaluation copy down every hour until it has been activated
# once, and this gate is too short to see that. The image brings a task that starts
# the clone's own period and then removes itself (bootstrap.ps1, 5a2). Check it
# before the RDP sign-in: it has to work on a VM that nobody ever opens.
LICENCE_SCRIPT=$(cat <<'PS'
$ErrorActionPreference = 'Stop'
$copy = Get-CimInstance SoftwareLicensingProduct -Filter "ApplicationID='55c92734-d682-4d71-983e-d6ec3f16059f' AND PartialProductKey IS NOT NULL" |
  Select-Object -First 1
if (-not $copy) { throw 'Windows reports no installed product key' }
$task = [int][bool](Get-ScheduledTask -TaskName 'kube-dc evaluation' -ErrorAction SilentlyContinue)
'{0} {1} {2} {3}' -f ($copy.Description -match 'TIMEBASED_EVAL'), $copy.LicenseStatus,
  [math]::Floor($copy.GracePeriodRemaining / 1440), $task
PS
)
LICENCE_CMD=$(printf '%s' "$LICENCE_SCRIPT" | iconv -f UTF-8 -t UTF-16LE | base64 -w0)
EVALUATION="" LICENCE="" DAYS="" TASK=""
for _ in $(seq 1 30); do
  read -r EVALUATION LICENCE DAYS TASK <<< "$(guest_ssh "$LPORT" yes \
    "powershell -NoProfile -NonInteractive -EncodedCommand $LICENCE_CMD" 2>/dev/null | tr -d '\r')" || true
  if [ "$TASK" = 0 ] && { [ "$EVALUATION" = False ] || [ "$LICENCE" = 1 ]; }; then break; fi
  sleep 30
done
case "$EVALUATION/$LICENCE/$TASK" in
  False/*/0) note "licence: not an evaluation edition (status $LICENCE)" ;;
  True/1/0)
    # 90 days for Windows 11, 180 for Windows Server. Less means that the period
    # began in the image, so that it runs out for all clones on the same day.
    [ "$DAYS" -ge 80 ] || fail "only $DAYS days of the evaluation are left in a new clone: the image was activated before its seal"
    note "licence: evaluation, $DAYS days left" ;;
  *) fail "Windows did not start this clone's evaluation period (evaluation=$EVALUATION status=$LICENCE task=$TASK) and will shut the VM down every hour. Check the clone's Internet access and its Application log (KEEP=1)." ;;
esac

RDP_CERT_SCRIPT=$(cat <<'PS'
$ErrorActionPreference = 'Stop'
$listener = Get-CimInstance -Namespace root/cimv2/TerminalServices -ClassName Win32_TSGeneralSetting -Filter "TerminalName='RDP-tcp'"
$thumbprint = $listener.SSLCertificateSHA1Hash
if (-not $thumbprint) { throw 'RDP listener certificate thumbprint missing' }
$certificate = Get-ChildItem 'Cert:\LocalMachine\Remote Desktop', 'Cert:\LocalMachine\My' |
  Where-Object Thumbprint -eq $thumbprint | Select-Object -First 1
if (-not $certificate) { throw 'RDP listener certificate missing from the machine certificate stores' }
$sha = [System.Security.Cryptography.SHA256]::Create()
try { [BitConverter]::ToString($sha.ComputeHash($certificate.RawData)).Replace('-', ':').ToLowerInvariant() }
finally { $sha.Dispose() }
PS
)
RDP_CERT_CMD=$(printf '%s' "$RDP_CERT_SCRIPT" | iconv -f UTF-8 -t UTF-16LE | base64 -w0)
RDP_FINGERPRINT=$(guest_ssh "$LPORT" yes "powershell -NoProfile -NonInteractive -EncodedCommand $RDP_CERT_CMD" | tr -d '\r') \
  || fail "could not read the active RDP certificate through the pinned SSH session"
[[ "$RDP_FINGERPRINT" =~ ^([0-9a-f]{2}:){31}[0-9a-f]{2}$ ]] || fail "invalid RDP certificate fingerprint from guest"

# "query session" prints the same table but ends with code 1 on Server 2025.
active_rdp_sessions() {
  guest_ssh "$LPORT" yes "qwinsta" | tr -d '\r' \
    | awk -v user="$GATE_USER" 'tolower($2) == tolower(user) && $1 ~ /^>?rdp-tcp#[0-9]+$/ && $4 == "Active" {print $3}'
}
# Carry the credential-bearing connection inside pinned SSH as FreeRDP can
# accept a mismatched fingerprint through its system trust policy. The direct
# API forward already verified that the guest RDP listener responds externally.
timeout 720 "${GATE_SSH[@]}" -o StrictHostKeyChecking=yes -p "$LPORT" -N -o ExitOnForwardFailure=yes \
  -L "127.0.0.1:$RDP_PORT:127.0.0.1:3389" "$GATE_LOGIN" >/dev/null 2>"$GATE_KEYDIR/rdp-tunnel" &
RDP_PF=$!
sleep 3
kill -0 "$RDP_PF" 2>/dev/null || fail "could not open the RDP tunnel inside pinned SSH: $(tail -n 3 "$GATE_KEYDIR/rdp-tunnel")"

# Keep the password out of the client argv and isolate the client cache.
printf '/v:127.0.0.1:%s\n/u:%s\n/d:%s\n/p:%s\n/sec:nla\n/cert:deny,fingerprint:sha256:%s\n' \
  "$RDP_PORT" "$GATE_USER" "$VM" "$GATE_PASSWORD" "$RDP_FINGERPRINT" > "$GATE_KEYDIR/rdp-args"
unset GATE_PASSWORD
# Tells a guest that stopped answering from a stuck tunnel. Runs in a subshell, so
# the tunnel that the gate holds in PF stays as it is.
new_connection() {
  local rc=0
  probe_port "$1" || rc=$?
  case "$rc" in 0) echo "is answered" ;; 1) echo "gets no answer" ;; *) echo "could not be opened" ;; esac
}
# What Windows does while SSH is silent. The guest agent needs no network.
guest_state() {
  local pod run pid="" out=""
  pod=$(kubectl -n "$NS" get pod -l "vm.kubevirt.io/name=$VM" --field-selector status.phase=Running -o jsonpath='{.items[0].metadata.name}') || return 1
  agent() { timeout 20 kubectl -n "$NS" exec "$pod" -c compute -- virsh -q qemu-agent-command "${NS}_$VM" "$1" </dev/null; }
  run=$(python3 - <<'PY'
import json
script = r"""Get-Date; (Get-CimInstance Win32_OperatingSystem).LastBootUpTime
Get-Service sshd, TermService | ft Name, Status -auto
Get-NetTCPConnection -LocalPort 22 -ErrorAction SilentlyContinue | ft LocalAddress, RemoteAddress, RemotePort, State -auto
Get-Process | sort CPU -desc | select -First 10 | ft Id, CPU, StartTime, Name -auto
Get-WinEvent -LogName OpenSSH/Operational -MaxEvents 10 | % { "$($_.TimeCreated) $($_.Message)" }
Get-WinEvent -FilterHashtable @{LogName='System'; StartTime=(Get-Date).AddMinutes(-5)} | % { "$($_.TimeCreated) $($_.Id) $($_.ProviderName)" }"""
print(json.dumps({"execute": "guest-exec", "arguments": {"path": "powershell.exe",
      "arg": ["-NoProfile", "-NonInteractive", "-Command", script], "capture-output": True}}))
PY
)
  # The agent serves one request at a time, so a healthy guest can refuse one too.
  for _ in 1 2 3 4 5; do
    pid=$(agent "$run" | python3 -c 'import json, sys; print(json.load(sys.stdin)["return"]["pid"])' 2>/dev/null) && break
    pid=""
    sleep 3
  done
  [ -n "$pid" ] || { echo "the guest agent does not answer either"; return 1; }
  for _ in $(seq 1 20); do
    sleep 3
    out=$(agent "{\"execute\":\"guest-exec-status\",\"arguments\":{\"pid\":$pid}}") || continue
    case "$out" in *'"exited":true'*) break ;; esac
  done
  case "$out" in *'"exited":true'*) ;; *) echo "the guest agent did not report the guest's state"; return 1 ;; esac
  echo "--- inside Windows"
  python3 -c 'import base64, json, sys; print(base64.b64decode(json.loads(sys.argv[1])["return"].get("out-data", "")).decode(errors="replace"))' "$out"
}
login_rdp() {
  local deadline sessions
  # One slow answer over the API relay says nothing about the image.
  local try asked
  for try in 1 2 3 4; do
    sessions=$(active_rdp_sessions) && break
    asked=$SECONDS
    note "  the session query got no answer; a new connection to port 22 $(new_connection 22)"
    if [ "$try" = 4 ]; then
      guest_state >&2 || true
      fail "could not query the initial Windows sessions"
    fi
    # The probe is part of the 15 seconds: it must not give the guest more time.
    asked=$((SECONDS - asked))
    [ "$asked" -ge 15 ] || sleep $((15 - asked))
  done
  [ -z "$sessions" ] || fail "the fixture user already has an active RDP session"
  XDG_CONFIG_HOME="$GATE_KEYDIR/config" setsid xvfb-run -a xfreerdp3 "/args-from:file:$GATE_KEYDIR/rdp-args" \
    > "$GATE_KEYDIR/rdp-log" 2>&1 &
  RDP_PID=$!
  deadline=$(( $(date +%s) + 180 ))
  while [ "$(date +%s)" -lt "$deadline" ] && kill -0 "$RDP_PID" 2>/dev/null; do
    if sessions=$(active_rdp_sessions 2>/dev/null) && [ -n "$sessions" ] \
      && kill -0 "$RDP_PID" 2>/dev/null && kill -0 "$RDP_PF" 2>/dev/null; then
      return 0
    fi
    sleep 5
  done
  kill -- "-$RDP_PID" 2>/dev/null || true
  wait "$RDP_PID" 2>/dev/null || true
  RDP_PID=""
  return 1
}

if ! login_rdp; then
  RDP_READY=0
  # Windows provisioning can reset the account password once before KubeVirt
  # reapplies the QGA credential on its five-minute refresh. Retry once, only
  # on authentication failure, to avoid repeated incorrect logon attempts.
  if grep -Eq 'ERRCONNECT_(LOGON_FAILURE|AUTHENTICATION_FAILED)' "$GATE_KEYDIR/rdp-log"; then
    note "RDP authentication failed during provisioning; waiting for QGA credential refresh"
    sleep 305
    login_rdp && RDP_READY=1
  fi
  if [ "$RDP_READY" != 1 ]; then
    grep -Eo 'ERRCONNECT_[A-Z0-9_]+' "$GATE_KEYDIR/rdp-log" | sort -u >&2 || true
    fail "RDP did not open an active desktop for the per-VM account; check QGA password synchronization and NLA"
  fi
fi
note "RDP OK — authenticated desktop session for $GATE_USER"

# One clone cannot show whether it inherited its identity from the image.
if [ -z "${FIRST_HOST_KEY:-}" ]; then
  note "the first clone passed, now a second one"
  cleanup
  trap - EXIT
  FIRST_HOST_KEY=$HOST_KEY exec bash "$0" "$@"
fi

echo "GATE PASS: two clones of $NS/$SNAP — $PROFILE clone, boot, agent, SSH provisioning with a host key of their own, licence and authenticated RDP verified"
