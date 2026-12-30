#!/usr/bin/env bash
# bake.sh -- bake, seal-check and export a Windows image (Windows 11, Windows Server
# 2022 or 2025) in one run.
#
# Runs every step of "Producer 2: Windows" in docs/platform/os-image-operations.md
# against the cluster your current kubectl context points at, in order, and stops at
# the first failure:
#
#   1. credentials   copy the cdi-os-images Secret and ConfigMap into golden-images-build
#   2. media         Microsoft's evaluation ISO and virtio-win, fetched in-cluster into
#                    the image bucket when absent, each checked against a pinned SHA-256
#   3. assets        build the bake assets ISO (build-iso.sh) and upload it under its
#                    content-addressed key when absent. The managed SSH service in it
#                    comes from the image builder that the CronJob
#                    kube-dc/vm-ssh-site-images runs
#   4. answer file   Secret <build>-sysprep with a one-off build password
#   5. remaster      the no-prompt installer ISO, when absent
#   6. bake          the build VM; progress is the guest's C:\bootstrap.log, and a FATAL
#                    line there stops the run (a failed bake never shuts the VM down)
#   7. seal          verify-seal.sh on the golden disk
#   8. export        compressed qcow2 into the bucket under
#                    windows/<release>/releases/<date>/sha256/<digest>/
#
# It ends by printing the DataVolume and VolumeSnapshot pair a Fleet commits to
# import the release, with the checksum, and the entry that offers the image with
# managed SSH. Run the gate (validate-clone.sh) before you use either.
#
# The image is a key-free evaluation copy, and each clone starts its own evaluation
# period. Each installation bakes its own copy from Microsoft's media, or replicates
# one it is entitled to with replicate-golden.yaml.
#
# Usage:
#   hack/windows/automated/bake.sh --version <11|2022|2025> --storage-class <fast-class> [--updates] [--replace]
#   hack/windows/automated/bake.sh --version <11|2022|2025> --storage-class <fast-class> --media-only
#
#   --version        the Windows release: 11 (Enterprise), or 2022 or 2025 (Server Standard)
#   --storage-class  a fast class that supports Filesystem volumes (rbd-vm, sc-fast, ...)
#   --updates        install Windows updates before the seal. Without it the image has the
#                    state of Microsoft's ISO. Takes one to three hours more, and the build
#                    VM needs Internet access
#   --replace        delete a previous build VM and its disks first
#   --media-only     stop after step 2: stage the installer media and exit
#   --cleanup        after a successful export, delete the build VM, its disks and the
#                    export scratch claim (the installer and virtio DataVolumes stay,
#                    so the next bake skips their import)
#
# Needs: kubectl (cluster-admin on the target), envsubst, curl, sha256sum, xorriso.
# Environment overrides: WIN_ISO_URL, WIN_ISO_SHA256 (Microsoft publishes a new ISO
# revision now and then; the media step fails on a digest change rather than baking
# from bytes nobody reviewed), BAKE_TIMEOUT_MIN (default 180, with --updates 480),
# VM_SSH_GUEST_EXE (a managed SSH program to install instead of the one in the
# installation's image builder, or none for an image without it).
# envsubst takes its variable list in single quotes on purpose: only those names are substituted.
# shellcheck disable=SC2016
set -euo pipefail

HERE=$(cd "$(dirname "$0")" && pwd)
NS=golden-images-build
WIN_VERSION=""
SC=""
UPDATES=0
REPLACE=0
MEDIA_ONLY=0
CLEANUP=0

# virtio-win 0.1.302, the version build-vm.yaml imports.
VIRTIO_URL=https://fedorapeople.org/groups/virt/virtio-win/direct-downloads/archive-virtio/virtio-win-0.1.302-1/virtio-win-0.1.302.iso
VIRTIO_SHA256=303f7ae40dad495d6ae474fdc571df58958a4dbc5c37a522d80f9a203867949d
VIRTIO_KEY=windows/virtio-win/0.1.302/virtio-win-0.1.302.iso

log() { printf '%s  %s\n' "$(date -u +%H:%M:%S)" "$*"; }
die() { log "FATAL: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --version) WIN_VERSION=${2:-}; shift 2 ;;
    --storage-class) SC=${2:-}; shift 2 ;;
    --updates) UPDATES=1; shift ;;
    --replace) REPLACE=1; shift ;;
    --media-only) MEDIA_ONLY=1; shift ;;
    --cleanup) CLEANUP=1; shift ;;
    -h|--help) sed -n '2,52p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown argument: $1 (see --help)" ;;
  esac
done
[ -n "$SC" ] || die "--storage-class is required (see --help)"
[ "$UPDATES" = 0 ] || BAKE_TIMEOUT_MIN=${BAKE_TIMEOUT_MIN:-480}
BAKE_TIMEOUT_MIN=${BAKE_TIMEOUT_MIN:-180}

# What differs between the releases. The media are Microsoft's evaluation ISOs.
#   WIN            prefix of the build objects
#   WIN_FAMILY     catalog family (GoldenImageSelection)
#   WIN_DIR, WIN_MEDIA, WIN_FILE   places in the image bucket
#   WIN_VIRTIO_DIR folder of this release on the virtio-win ISO
#   WIN_IMAGE_KEY, WIN_IMAGE   the edition in install.wim, by NAME or by INDEX
#   WIN_VOLID      volume label of the ISO
#   WIN_CLIENT     true: TPM and Secure Boot, which Windows 11 requires
case "$WIN_VERSION" in
  11)
    WIN=win11 WIN_FAMILY=windows-11-golden OS_NAME="Windows 11 Enterprise (Golden Image)"
    WIN_DIR=windows/11 WIN_MEDIA=win11-x64 WIN_FILE=windows11-x64-golden.qcow2
    WIN_VIRTIO_DIR=w11 WIN_IMAGE_KEY=NAME WIN_IMAGE="Windows 11 Enterprise Evaluation"
    WIN_VOLID=CCCOMA_X64FRE_EN-US_DV9 WIN_DISK_GIB=64 WIN_CLIENT=true
    # Windows 11 24H2, build 26100.1742 (5,387,960,320 bytes).
    ISO_URL=https://software-static.download.prss.microsoft.com/dbazure/888969d5-f34g-4e03-ac9d-1f9786c66749/26100.1742.240906-0331.ge_release_svc_refresh_CLIENTENTERPRISEEVAL_OEMRET_x64FRE_en-us.iso
    ISO_SHA256=755a90d43e826a74b9e1932a34788b898e028272439b777e5593dee8d53622ae ;;
  2022|2025)
    WIN=ws$WIN_VERSION WIN_FAMILY=windows-server-$WIN_VERSION OS_NAME="Windows Server $WIN_VERSION Standard (Evaluation)"
    WIN_DIR=windows/server-$WIN_VERSION WIN_MEDIA=winserver$WIN_VERSION-x64 WIN_FILE=windows-server-$WIN_VERSION-x64-golden.qcow2
    # Image 2 is Standard with Desktop Experience on both.
    WIN_VIRTIO_DIR=2k${WIN_VERSION:2} WIN_IMAGE_KEY=INDEX WIN_IMAGE=2
    WIN_VOLID=SSS_X64FREE_EN-US_DV9 WIN_DISK_GIB=40 WIN_CLIENT=false
    if [ "$WIN_VERSION" = 2022 ]; then
      # Build 20348.169 (5,044,094,976 bytes), as the fwlink served it on 2026-12-11.
      ISO_URL='https://go.microsoft.com/fwlink/p/?LinkID=2195280&clcid=0x409&culture=en-us&country=US'
      ISO_SHA256=3e4fa6d8507b554856fc9ca6079cc402df11a8b79344871669f0251535255325
    else
      # Build 26100.1742 (6,014,152,704 bytes), as the fwlink served it on 2026-12-10.
      ISO_URL='https://go.microsoft.com/fwlink/?linkid=2293312'
      ISO_SHA256=d0ef4502e350e3c6c53c15b1b3020d38a5ded011bf04998e950720ac8579b23d
    fi ;;
  *) die "--version must be 11, 2022 or 2025 (see --help)" ;;
esac
WIN_ISO_URL=${WIN_ISO_URL:-$ISO_URL}
WIN_ISO_SHA256=${WIN_ISO_SHA256:-$ISO_SHA256}
WIN_ISO_KEY=$WIN_DIR/latest/$WIN_MEDIA.iso
NOPROMPT_KEY=$WIN_DIR/latest/$WIN_MEDIA-noprompt.iso
VM=$WIN-golden-build
HELPER=$WIN-bucket
BAKE_STORAGE_CLASS=$SC
export WIN WIN_FAMILY WIN_DIR WIN_MEDIA WIN_FILE WIN_VIRTIO_DIR WIN_IMAGE_KEY WIN_IMAGE WIN_VOLID WIN_DISK_GIB WIN_CLIENT BAKE_STORAGE_CLASS
# The templates here hold shell variables of their own, so envsubst gets the names it may replace.
render() {  # template
  envsubst '${WIN} ${WIN_FAMILY} ${WIN_DIR} ${WIN_MEDIA} ${WIN_FILE} ${WIN_VIRTIO_DIR} ${WIN_IMAGE_KEY} ${WIN_IMAGE} ${WIN_VOLID} ${WIN_DISK_GIB} ${WIN_CLIENT} ${WIN_BUILD_ADMIN_PASSWORD} ${BAKE_STORAGE_CLASS} ${IMAGE_BUCKET_URL} ${ASSETS_ISO_KEY}' < "$HERE/$1"
}
for c in kubectl envsubst curl sha256sum xorriso; do
  command -v "$c" >/dev/null || die "$c is not installed"
done

WORK=$(mktemp -d)
chmod 700 "$WORK"
cleanup_local() {
  kubectl -n "$NS" delete pod "$HELPER" "$WIN-guest" --ignore-not-found --wait=false >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup_local EXIT

log "$OS_NAME  cluster: $(kubectl config current-context)  storage class: $SC"
kubectl get storageclass "$SC" >/dev/null || die "storage class $SC not found"
kubectl get crd virtualmachines.kubevirt.io datavolumes.cdi.kubevirt.io >/dev/null \
  || die "KubeVirt and CDI are required"

# ---------- 1. credentials ----------
kubectl apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Namespace
metadata:
  name: $NS
  labels:
    kube-dc.com/system: "true"
    kube-dc.com/system-component: windows-bake
    pod-security.kubernetes.io/enforce: privileged
EOF
# Rebuilt from the data alone: the originals carry the OBC's owner references and UID.
kubectl -n kube-dc get secret cdi-os-images -o go-template="apiVersion: v1
kind: Secret
metadata: { name: cdi-os-images, namespace: $NS }
type: Opaque
data:
{{range \$k, \$v := .data}}  {{\$k}}: {{\$v}}
{{end}}" | kubectl apply -f - >/dev/null
kubectl -n kube-dc get configmap cdi-os-images -o go-template="apiVersion: v1
kind: ConfigMap
metadata: { name: cdi-os-images, namespace: $NS }
data:
{{range \$k, \$v := .data}}  {{\$k}}: {{printf \"%q\" \$v}}
{{end}}" | kubectl apply -f - >/dev/null
BUCKET_HOST=$(kubectl -n "$NS" get configmap cdi-os-images -o jsonpath='{.data.BUCKET_HOST}')
BUCKET_PORT=$(kubectl -n "$NS" get configmap cdi-os-images -o jsonpath='{.data.BUCKET_PORT}')
BUCKET_NAME=$(kubectl -n "$NS" get configmap cdi-os-images -o jsonpath='{.data.BUCKET_NAME}')
[ -n "$BUCKET_HOST" ] && [ -n "$BUCKET_NAME" ] || die "kube-dc/cdi-os-images has no bucket endpoint"
[ "$BUCKET_NAME" = cdi-os-images ] || die "bucket is $BUCKET_NAME; the bake manifests expect cdi-os-images"
case "${BUCKET_PORT:-80}" in
  80) IMAGE_BUCKET_URL="http://${BUCKET_HOST}/${BUCKET_NAME}" ;;
  *) IMAGE_BUCKET_URL="http://${BUCKET_HOST}:${BUCKET_PORT}/${BUCKET_NAME}" ;;
esac
log "1/8 credentials copied; bucket $IMAGE_BUCKET_URL"

# The pods below move gigabytes. Prefer a worker: on a control plane node they slow etcd.
WORKER_NODES="affinity: { nodeAffinity: { preferredDuringSchedulingIgnoredDuringExecution: [{ weight: 100, preference: { matchExpressions: [{ key: node-role.kubernetes.io/control-plane, operator: DoesNotExist }] } }] } }"

# A helper pod for bucket reads and the assets upload. Credentials stay in the cluster.
kubectl -n "$NS" delete pod "$HELPER" --ignore-not-found --wait=true >/dev/null
kubectl apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata: { name: $HELPER, namespace: $NS }
spec:
  restartPolicy: Never
  $WORKER_NODES
  containers:
    - name: aws
      image: alpine:3.20
      command: ["sh", "-c", "apk add --no-cache aws-cli >/dev/null && touch /tmp/ready && sleep 21600"]
      env:
        - { name: AWS_ACCESS_KEY_ID, valueFrom: { secretKeyRef: { name: cdi-os-images, key: AWS_ACCESS_KEY_ID } } }
        - { name: AWS_SECRET_ACCESS_KEY, valueFrom: { secretKeyRef: { name: cdi-os-images, key: AWS_SECRET_ACCESS_KEY } } }
        - { name: AWS_ENDPOINT_URL, value: "http://${BUCKET_HOST}:${BUCKET_PORT:-80}" }
        - { name: AWS_DEFAULT_REGION, value: us-east-1 }
EOF
kubectl -n "$NS" wait pod/"$HELPER" --for=condition=Ready --timeout=300s >/dev/null
for _ in $(seq 1 60); do
  kubectl -n "$NS" exec "$HELPER" -- test -f /tmp/ready 2>/dev/null && break
  sleep 5
done
bucket() { kubectl -n "$NS" exec "$HELPER" -- "$@"; }
has_key() { bucket aws s3api head-object --bucket "$BUCKET_NAME" --key "$1" >/dev/null 2>&1; }

# ---------- 2. media ----------
fetch_media() {  # key url sha256
  local job="$WIN-media-$3"; job=${job:0:30}
  log "2/8 fetching $(basename "$1") into the bucket"
  kubectl -n "$NS" delete job "$job" --ignore-not-found --wait=true >/dev/null
  kubectl apply -f - >/dev/null <<EOF
apiVersion: batch/v1
kind: Job
metadata: { name: $job, namespace: $NS }
spec:
  backoffLimit: 1
  template:
    spec:
      restartPolicy: Never
      $WORKER_NODES
      containers:
        - name: fetch
          image: alpine:3.20
          env:
            - { name: AWS_ACCESS_KEY_ID, valueFrom: { secretKeyRef: { name: cdi-os-images, key: AWS_ACCESS_KEY_ID } } }
            - { name: AWS_SECRET_ACCESS_KEY, valueFrom: { secretKeyRef: { name: cdi-os-images, key: AWS_SECRET_ACCESS_KEY } } }
            - { name: AWS_ENDPOINT_URL, value: "http://${BUCKET_HOST}:${BUCKET_PORT:-80}" }
            - { name: AWS_DEFAULT_REGION, value: us-east-1 }
          command: ["sh", "-euc"]
          args:
            - |
              set -o pipefail
              apk add --no-cache aws-cli curl >/dev/null
              # Stream into the bucket, then hash what the bucket returns: that checks
              # the stored bytes, not only the download.
              curl -fsSL --retry 5 --retry-all-errors "$2" | aws s3 cp --no-progress - "s3://$BUCKET_NAME/$1"
              GOT=\$(aws s3 cp --no-progress "s3://$BUCKET_NAME/$1" - | sha256sum | cut -d' ' -f1)
              if [ "\$GOT" != "$3" ]; then
                aws s3 rm "s3://$BUCKET_NAME/$1"
                echo "MEDIA_BAD sha256=\$GOT expected=$3"; exit 1
              fi
              echo "MEDIA_OK $1 sha256=\$GOT"
EOF
  wait_job "$job" 90
  kubectl -n "$NS" delete job "$job" --wait=false >/dev/null
}
wait_job() {  # name timeout-minutes
  local deadline=$(( $(date +%s) + $2 * 60 )) s
  while :; do
    s=$(kubectl -n "$NS" get job "$1" -o jsonpath='{.status.succeeded}/{.status.conditions[?(@.type=="Failed")].status}')
    case "$s" in 1/*) return 0 ;; */True) kubectl -n "$NS" logs job/"$1" --tail=20 >&2 || true; die "job $1 failed" ;; esac
    [ "$(date +%s)" -lt "$deadline" ] || die "job $1 did not finish in $2 minutes"
    sleep 20
  done
}
# Microsoft's ISO is only the source of the no-prompt one (step 5).
has_key "$NOPROMPT_KEY" || has_key "$WIN_ISO_KEY" || fetch_media "$WIN_ISO_KEY" "$WIN_ISO_URL" "$WIN_ISO_SHA256"
has_key "$VIRTIO_KEY" || fetch_media "$VIRTIO_KEY" "$VIRTIO_URL" "$VIRTIO_SHA256"
log "2/8 media present"
[ "$MEDIA_ONLY" = 0 ] || { log "--media-only: done"; exit 0; }

# The build VM, its golden disk and its assets ISO belong to one bake. A golden disk
# left without a VM may be sealed and not yet exported, so replacing it is explicit.
# Checked here too, because step 4 replaces the answer file that a build VM still uses.
refuse_earlier_bake() {
  [ "$REPLACE" = 0 ] || return 0
  if kubectl -n "$NS" get vm "$VM" >/dev/null 2>&1 || kubectl -n "$NS" get dv "$WIN-golden-disk" >/dev/null 2>&1; then
    die "an earlier bake's VM or golden disk is still in $NS; pass --replace to delete them"
  fi
}
refuse_earlier_bake

# ---------- 3. assets ISO ----------
# The managed SSH service of Windows VMs, from the image that builds this
# installation's managed Linux images. An installation that selects prepared images
# has no such CronJob, and neither has one without managed SSH.
if [ "${VM_SSH_GUEST_EXE:-}" = none ]; then
  VM_SSH_GUEST_EXE=""
elif [ -z "${VM_SSH_GUEST_EXE:-}" ]; then
  BUILDER=$(kubectl -n kube-dc get cronjob vm-ssh-site-images --ignore-not-found \
    -o jsonpath='{.spec.jobTemplate.spec.template.spec.containers[0].image}')
  if [ -n "$BUILDER" ]; then
    GUEST_FILE=/opt/vm-ssh/windows/vm-ssh-guest.exe
    kubectl -n "$NS" delete pod "$WIN-guest" --ignore-not-found --wait=true >/dev/null
    kubectl -n "$NS" run "$WIN-guest" --image="$BUILDER" --restart=Never --command -- sleep 1800 >/dev/null
    kubectl -n "$NS" wait pod/"$WIN-guest" --for=condition=Ready --timeout=600s >/dev/null \
      || die "could not start $BUILDER to read the managed SSH service"
    kubectl -n "$NS" exec "$WIN-guest" -- cat "$GUEST_FILE" > "$WORK/vm-ssh-guest.exe" \
      || die "$BUILDER has no managed SSH service for Windows; update it, or set VM_SSH_GUEST_EXE to the program or to none"
    [ "$(kubectl -n "$NS" exec "$WIN-guest" -- sha256sum "$GUEST_FILE" | cut -d' ' -f1)" = "$(sha256sum "$WORK/vm-ssh-guest.exe" | cut -d' ' -f1)" ] \
      || die "the managed SSH service was not copied completely"
    kubectl -n "$NS" delete pod "$WIN-guest" --wait=false >/dev/null
    VM_SSH_GUEST_EXE=$WORK/vm-ssh-guest.exe
  elif [ -n "$(kubectl -n vm-ssh-image-candidates get configmap vm-ssh-managed-images --ignore-not-found -o name)" ]; then
    die "this installation has managed SSH images but does not build them; set VM_SSH_GUEST_EXE to the service program, or to none"
  fi
fi
[ -n "${VM_SSH_GUEST_EXE:-}" ] || log "3/8 no managed SSH service; VMs from this image cannot offer managed SSH"
export VM_SSH_GUEST_EXE=${VM_SSH_GUEST_EXE:-}
"$HERE/build-iso.sh" "$WORK/assets.iso" >/dev/null
ASSETS_SHA=$(sha256sum "$WORK/assets.iso" | cut -d' ' -f1)
ASSETS_ISO_KEY="windows/bake-assets/sha256-${ASSETS_SHA:0:12}/kube-dc-windows-bake-assets.iso"
if ! has_key "$ASSETS_ISO_KEY"; then
  kubectl -n "$NS" cp "$WORK/assets.iso" "$HELPER:/tmp/assets.iso" >/dev/null
  bucket aws s3 cp --no-progress /tmp/assets.iso "s3://$BUCKET_NAME/$ASSETS_ISO_KEY" >/dev/null
fi
log "3/8 assets ISO $ASSETS_ISO_KEY"

# ---------- 4. answer file ----------
# A one-off password for the build's Administrator; bootstrap.ps1 retires it before sealing.
# A finite input: tr reading /dev/urandom into head dies of SIGPIPE under pipefail.
WIN_BUILD_ADMIN_PASSWORD="Bake-$(head -c 48 /dev/urandom | base64 | LC_ALL=C tr -dc 'A-Za-z0-9' | cut -c1-16)-7q"
export WIN_BUILD_ADMIN_PASSWORD
render autounattend.xml > "$WORK/autounattend.xml"
unset WIN_BUILD_ADMIN_PASSWORD
SYSPREP=(--from-file=autounattend.xml="$WORK/autounattend.xml")
# bootstrap.ps1 looks for this file on the attached CDs and installs updates when it is there.
[ "$UPDATES" = 0 ] || SYSPREP+=(--from-literal=apply-updates.enabled=yes)
# Replaced, not applied: a key of an earlier bake must not stay.
kubectl -n "$NS" delete secret "$WIN-sysprep" --ignore-not-found >/dev/null
kubectl -n "$NS" create secret generic "$WIN-sysprep" "${SYSPREP[@]}" >/dev/null
rm -f "$WORK/autounattend.xml"
log "4/8 answer file in Secret $WIN-sysprep"

# ---------- 5. remaster ----------
if ! has_key "$NOPROMPT_KEY"; then
  log "5/8 remastering the installer ISO (about 10 minutes)"
  kubectl -n "$NS" delete job "$WIN-iso-remaster" --ignore-not-found --wait=true >/dev/null
  render remaster-noprompt-iso.yaml | kubectl apply -f - >/dev/null
  wait_job "$WIN-iso-remaster" 60
  kubectl -n "$NS" delete job "$WIN-iso-remaster" --wait=true >/dev/null
  kubectl -n "$NS" delete pvc "$WIN-iso-remaster-scratch" --ignore-not-found --wait=false >/dev/null
fi
log "5/8 installer $NOPROMPT_KEY"

# ---------- 6. bake ----------
refuse_earlier_bake
kubectl -n "$NS" delete vm "$VM" --ignore-not-found --wait=true --timeout=300s >/dev/null
kubectl -n "$NS" delete dv "$WIN-golden-disk" "$WIN-bake-assets-iso" --ignore-not-found --wait=true --timeout=300s >/dev/null
# The installer and virtio DataVolumes are reused across bakes, but CDI cannot change a
# DataVolume: one from another URL or on another storage class is imported again.
reuse_or_reimport() {  # datavolume url
  local have
  have=$(kubectl -n "$NS" get dv "$1" -o jsonpath='{.spec.source.http.url} {.spec.storage.storageClassName}' 2>/dev/null || true)
  if [ -n "$have" ] && [ "$have" != "$2 $SC" ]; then
    log "6/8 importing $1 again: it was $have"
    kubectl -n "$NS" delete dv "$1" --wait=true --timeout=300s >/dev/null
  fi
}
reuse_or_reimport "$WIN-installer-iso" "$IMAGE_BUCKET_URL/$NOPROMPT_KEY"
reuse_or_reimport "$WIN-virtio-win-iso" "$IMAGE_BUCKET_URL/$VIRTIO_KEY"
export IMAGE_BUCKET_URL ASSETS_ISO_KEY
render build-vm.yaml | kubectl apply -f - >/dev/null
log "6/8 build VM started; a bake takes 25-60 minutes$([ "$UPDATES" = 0 ] || echo ", updates one to three hours more")"

# The guest log, read through the guest agent once bootstrap.ps1 has installed it.
read_guest_log() {
  local pod
  pod=$(kubectl -n "$NS" get pod -l vm.kubevirt.io/name="$VM" -o jsonpath='{.items[0].metadata.name}' 2>/dev/null) || return 0
  [ -n "$pod" ] || return 0
  kubectl -n "$NS" exec "$pod" -c compute -- bash -c '
    V="virsh -c qemu+unix:///session?socket=/var/run/libvirt/virtqemud-sock"
    D=$1
    H=$($V qemu-agent-command "$D" "{\"execute\":\"guest-file-open\",\"arguments\":{\"path\":\"C:\\\\bootstrap.log\",\"mode\":\"r\"}}" 2>/dev/null \
      | sed -n "s/.*\"return\":\([0-9]*\).*/\1/p")
    [ -n "$H" ] || exit 0
    $V qemu-agent-command "$D" "{\"execute\":\"guest-file-read\",\"arguments\":{\"handle\":$H,\"count\":1000000}}" 2>/dev/null \
      | sed -n "s/.*\"buf-b64\":\"\([^\"]*\)\".*/\1/p" | base64 -d
    # While this handle is open, bootstrap.ps1 cannot write its log.
    for i in 1 2 3 4 5; do
      $V qemu-agent-command "$D" "{\"execute\":\"guest-file-close\",\"arguments\":{\"handle\":$H}}" >/dev/null 2>&1 && break
      sleep 2
    done' \
    _ "${NS}_${VM}" 2>/dev/null | tr -d '\000\r' || true
}
deadline=$(( $(date +%s) + BAKE_TIMEOUT_MIN * 60 ))
last=""
# A VM read right after it is created can still show Stopped, before KubeVirt starts
# it (the first Server 2022 run took that for the sealed shutdown). Only a Stopped
# that follows a start counts.
started=0
while :; do
  status=$(kubectl -n "$NS" get vm "$VM" -o jsonpath='{.status.printableStatus}' 2>/dev/null || true)
  case "$status" in
    Stopped) [ "$started" = 1 ] && break ;;
    ''|Stopping) ;;
    *) started=1 ;;
  esac
  guest=$(read_guest_log)
  if grep -aq 'FATAL:' <<<"$guest"; then
    printf '%s\n' "$guest" | grep -a -A5 'FATAL:' >&2
    die "the bake failed in the guest; the VM is left running for inspection"
  fi
  line=$(printf '%s\n' "$guest" | grep -av '^[[:space:]]*$' | tail -1 | cut -c1-150 || true)
  [ -n "$line" ] && [ "$line" != "$last" ] && log "      $line" && last=$line
  [ "$(date +%s)" -lt "$deadline" ] || die "the bake did not finish in $BAKE_TIMEOUT_MIN minutes (VM $status)"
  sleep 60
done
log "6/8 build VM sealed and stopped"

# ---------- 7. seal ----------
EXPECT_VM_SSH=${VM_SSH_GUEST_EXE:+yes} EXPECT_UPDATES=$([ "$UPDATES" = 0 ] || echo yes) \
  "$HERE/verify-seal.sh" "$NS" "$WIN-golden-disk" "$VM"
log "7/8 seal verified"

# ---------- 8. export ----------
kubectl -n "$NS" delete job "$WIN-export-golden" --ignore-not-found --wait=true >/dev/null
kubectl -n "$NS" delete pvc "$WIN-export-scratch" --ignore-not-found --wait=true >/dev/null
render export-golden.yaml | kubectl apply -f - >/dev/null
log "8/8 exporting (5-20 minutes)"
wait_job "$WIN-export-golden" 120
RESULT=$(kubectl -n "$NS" logs job/"$WIN-export-golden" | grep '^EXPORT_OK' | tail -1)
[ -n "$RESULT" ] || die "the export job finished without EXPORT_OK"
KEY=$(printf '%s' "$RESULT" | sed -n 's/.* key=\([^ ]*\).*/\1/p')
SHA=$(printf '%s' "$RESULT" | sed -n 's/.* sha256=\([0-9a-f]*\).*/\1/p')
BYTES=$(printf '%s' "$RESULT" | sed -n 's/.* bytes=\([0-9]*\).*/\1/p')
log "8/8 $RESULT"
kubectl -n "$NS" delete job "$WIN-export-golden" --wait=false >/dev/null
kubectl -n "$NS" delete pvc "$WIN-export-scratch" --wait=false >/dev/null
if [ "$CLEANUP" = 1 ]; then
  kubectl -n "$NS" delete vm "$VM" --wait=true --timeout=300s >/dev/null
  kubectl -n "$NS" delete dv "$WIN-golden-disk" "$WIN-bake-assets-iso" --ignore-not-found --wait=false >/dev/null
  kubectl -n "$NS" delete secret "$WIN-sysprep" --ignore-not-found >/dev/null
fi

DATE=$(printf '%s' "$KEY" | sed -n 's|.*/releases/\([0-9-]*\)/.*|\1|p' | tr -d -)
NAME="golden-${WIN_FAMILY%-golden}-${DATE}-block-${SHA:0:8}"
cat <<EOF

Release ready. Import it with this pair in your Fleet, set the URL to an address your
CDI importer can reach (this cluster's bucket, or its public S3 hostname), run the gate
(validate-clone.sh) and only then point the GoldenImageSelection at the snapshot.

apiVersion: cdi.kubevirt.io/v1beta1
kind: DataVolume
metadata:
  name: $NAME
  namespace: golden-images-block
  labels: { kube-dc.com/golden-os: $WIN_FAMILY, kube-dc.com/golden-mode: Block }
  annotations:
    kube-dc.com/os-name: $OS_NAME
    cdi.kubevirt.io/storage.bind.immediate.requested: "true"
spec:
  source:
    http:
      url: $IMAGE_BUCKET_URL/$KEY
      checksum: sha256:$SHA
  storage:
    storageClassName: <rwx-block-class>
    accessModes: [ReadWriteMany]
    volumeMode: Block
    resources: { requests: { storage: ${WIN_DISK_GIB}Gi } }
---
apiVersion: snapshot.storage.k8s.io/v1
kind: VolumeSnapshot
metadata:
  name: $NAME
  namespace: golden-images-block
  labels: { kube-dc.com/golden-os: $WIN_FAMILY, kube-dc.com/golden-mode: Block }
  annotations:
    kube-dc.com/os-name: $OS_NAME
spec:
  volumeSnapshotClassName: <retain-snapshot-class>
  source:
    persistentVolumeClaimName: $NAME
EOF
[ -z "$VM_SSH_GUEST_EXE" ] || cat <<EOF

To offer this image with managed SSH, add this entry to the site sources of the image
builder after the gate has passed. See "Offer a Windows image with managed SSH" in
docs/platform/os-image-operations.md.

"${WIN_FAMILY%-golden}": {
  "catalogOS": "$OS_NAME", "login": "kube-dc", "firmware": "efi", "minimumGiB": $WIN_DISK_GIB,
  "url": "https://<public S3 hostname>/$BUCKET_NAME/$KEY",
  "sha256": "$SHA", "sizeBytes": $BYTES,
  "bootTest": "two-clone-kvm-passed"
}
EOF
