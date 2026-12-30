#!/usr/bin/env bash
# verify-seal.sh — assert a Windows golden disk is genuinely sealed.
#
# "The VM reached Stopped" is NOT a seal. One bake stopped with C:\BUILD_FAILED on
# disk; two others stopped having never run bootstrap.ps1 at all. Only the disk can
# say which happened.
#
# FIND THE WINDOWS PARTITION, DO NOT ASSUME IT. Earlier runs of this check mounted a
# hardcoded offset (sector 1312768, the layout our autounattend usually produces) and
# reported "no bootstrap.log" — a conclusion that is indistinguishable from having
# read the wrong volume. A bake that partitions differently would be misdiagnosed as a
# bake that never ran. Parse the partition table and pick the largest Microsoft basic
# data partition, which is what C: always is here.
#
# EXPECT_VM_SSH=yes: the bake media carried the managed SSH service, so an image
# without it fails. EXPECT_UPDATES=yes: the bake was asked to install Windows updates,
# so an image that does not say it is up to date fails.
set -euo pipefail
NS="${1:-golden-images-build}"
PVC="${2:-win11-golden-disk}"
BUILD_VM="${3:-win11-golden-build}"
INSTANCE=$(kubectl -n "$NS" get vmi "$BUILD_VM" --ignore-not-found \
  -o 'jsonpath={.metadata.name}{" "}{.status.phase}')
case "$INSTANCE" in
  ""|"$BUILD_VM Succeeded") ;;
  *) echo "FAIL wait for $NS/$BUILD_VM to shut down before verifying the disk" >&2; exit 1 ;;
esac
POD=""
UID_PRECONDITION=""
cleanup() {
  if [ -n "$POD" ] && [ -n "$UID_PRECONDITION" ]; then
    printf '{"apiVersion":"v1","kind":"DeleteOptions","preconditions":{"uid":"%s"}}' "$UID_PRECONDITION" \
      | kubectl --request-timeout=10s delete --raw "/api/v1/namespaces/$NS/pods/$POD" -f - >/dev/null \
      || echo "Could not clean up seal verifier $NS/$POD" >&2
  fi
}
trap cleanup EXIT

POD_INFO=$(kubectl create -f - -o 'jsonpath={.metadata.name}{" "}{.metadata.uid}' <<POD
apiVersion: v1
kind: Pod
metadata: { generateName: verify-seal-, namespace: ${NS} }
spec:
  restartPolicy: Never
  containers:
    - name: v
      image: debian:12-slim
      securityContext: { privileged: true }
      command: ["sleep","1800"]
      volumeMounts: [{ name: d, mountPath: /disk }]
  volumes:
    - name: d
      persistentVolumeClaim: { claimName: ${PVC}, readOnly: true }
POD
)
read -r POD UID_PRECONDITION <<< "$POD_INFO"
for _ in $(seq 1 60); do
  [ "$(kubectl -n "$NS" get pod "$POD" -o jsonpath='{.status.phase}' 2>/dev/null)" = "Running" ] && break
  sleep 5
done

kubectl -n "$NS" exec "$POD" -- bash -euo pipefail -c '
apt-get update -qq >/dev/null 2>&1
apt-get install -y -qq ntfs-3g fdisk util-linux >/dev/null 2>&1

# Largest "Microsoft basic data" partition = C:. Printed in 512-byte sectors.
START=$(fdisk -l -o Start,Sectors,Type /disk/disk.img 2>/dev/null \
        | awk "/Microsoft basic data/ {if (\$2>max) {max=\$2; s=\$1}} END {print s}")
[ -n "$START" ] || { echo "FAIL: no Microsoft basic data partition found"; exit 1; }
OFF=$((START * 512))
echo "windows partition at sector $START (offset $OFF)"

SIG=$(dd if=/disk/disk.img bs=512 skip="$START" count=1 2>/dev/null | head -c 11 | tr -d "\0")
case "$SIG" in
  *NTFS*)     echo "OK   partition is NTFS" ;;
  *FVE-FS*)   echo "FAIL BitLocker-encrypted (-FVE-FS-) — sealed to the BUILD TPM, unusable"; exit 1 ;;
  *)          echo "FAIL unrecognised partition signature: $SIG"; exit 1 ;;
esac

mkdir -p /mnt/w
# `mount -o loop` needs a loop device node, and a slim image often ships none --
# "failed to setup loop device" then looks exactly like a corrupt image. Create a few
# nodes if the kernel has not exposed them, then attach explicitly so the failure mode
# is legible.
for i in 0 1 2 3 4 5 6 7; do
  [ -e /dev/loop$i ] || mknod /dev/loop$i b 7 $i 2>/dev/null || true
done
LOOP=$(losetup --find --show --read-only --offset "$OFF" /disk/disk.img)
[ -n "$LOOP" ] || { echo "FAIL could not attach a loop device to the golden disk"; exit 1; }
echo "OK   attached $LOOP at offset $OFF"
trap "umount /mnt/w 2>/dev/null || true; losetup -d \"$LOOP\" 2>/dev/null || true" EXIT
mount -t ntfs-3g -o ro,force "$LOOP" /mnt/w
# Mark the loop for automatic detach when the mount closes, even if the pod
# is interrupted before the shell can run its EXIT trap.
losetup -d "$LOOP"
trap "umount /mnt/w 2>/dev/null || true" EXIT

fail=0
if [ -f /mnt/w/BUILD_FAILED ]; then echo "FAIL BUILD_FAILED: $(cat /mnt/w/BUILD_FAILED)"; fail=1
else echo "OK   no BUILD_FAILED"; fi

if [ ! -f /mnt/w/BUILD_OK ] || ! tr -d "\r" < /mnt/w/BUILD_OK | grep -Fx "kube-dc-windows-seal-v2" >/dev/null; then
  echo "FAIL BUILD_OK missing the current seal marker; bake from updated assets"; fail=1
else echo "OK   BUILD_OK from current bake assets"; fi

# The bootstrap writes BUILD_OK before invoking Sysprep. Windows Setup must
# also have recorded successful generalization on the stopped build disk.
STATE=/mnt/w/Windows/Setup/State/State.ini
if [ ! -f "$STATE" ] || ! tr -d "\000\r" < "$STATE" | grep -Ex "ImageState=\"?IMAGE_STATE_GENERALIZE_RESEAL_TO_OOBE\"?" >/dev/null; then
  echo "FAIL Windows Setup did not record generalization to OOBE"; fail=1
else echo "OK   Windows image generalized to OOBE"; fi

# Without this task a clone can miss its activation and then shuts down every hour
# (bootstrap.ps1, 5a2).
if [ -f "/mnt/w/Windows/System32/Tasks/kube-dc evaluation" ]; then echo "OK   a clone starts its own evaluation period"
else echo "FAIL the task that starts the evaluation period of a clone is missing"; fail=1; fi

if [ -f /mnt/w/kube-dc-bootstrap.ps1 ]; then echo "FAIL resume script shipped in the image"; fail=1
else echo "OK   no resume script"; fi

if [ ! -f /mnt/w/bootstrap.log ]; then
  echo "FAIL bootstrap.log absent — the first-logon script never ran"; fail=1
else
  TAIL=$(iconv -f UTF-16LE -t UTF-8 /mnt/w/bootstrap.log 2>/dev/null | tail -1)
  case "$TAIL" in
    *sysprep*) echo "OK   bootstrap.log ends on sysprep" ;;
    *)         echo "FAIL bootstrap.log does not end on sysprep; last line: $TAIL"; fail=1 ;;
  esac
  # Managed SSH: the service is in the image, and no state of the build VM is.
  SSHSVC=$(iconv -f UTF-16LE -t UTF-8 /mnt/w/bootstrap.log 2>/dev/null | tr -d "\r" | sed -n "s/.*managed SSH service \(.*\) installed$/\1/p" | tail -1)
  if [ -z "$SSHSVC" ] && [ -n "$1" ]; then echo "FAIL bootstrap.log does not say that the managed SSH service was installed"; fail=1
  elif [ -z "$SSHSVC" ]; then echo "NOTE no managed SSH service in this image"
  elif [ ! -s "/mnt/w/Program Files/kube-dc-vm-ssh/vm-ssh-guest.exe" ]; then echo "FAIL the managed SSH service is missing"; fail=1
  elif [ -e /mnt/w/ProgramData/ssh/kube-dc-managed ]; then echo "FAIL managed SSH state of the build VM in the image"; fail=1
  else echo "OK   managed SSH service $SSHSVC"; fi
  BUILD=$(iconv -f UTF-16LE -t UTF-8 /mnt/w/bootstrap.log 2>/dev/null | tr -d "\r" | sed -n "s/.*Windows is up to date: build //p" | tail -1)
  if [ -n "$BUILD" ]; then echo "OK   Windows updated to build $BUILD"
  elif [ -n "$2" ]; then echo "FAIL bootstrap.log does not say that Windows is up to date"; fail=1
  else echo "NOTE no Windows updates in this image"; fi
fi

# Only the right folder can show that something is not in it.
if [ ! -f /mnt/w/ProgramData/ssh/sshd_config ]; then echo "FAIL no ProgramData/ssh/sshd_config"; fail=1
elif ls /mnt/w/ProgramData/ssh/ssh_host_* >/dev/null 2>&1; then echo "FAIL SSH host keys in the image"; fail=1
else echo "OK   no SSH host keys"; fi
[ "$fail" = 0 ] && echo "SEAL VERIFIED" || { echo "SEAL NOT VERIFIED"; exit 1; }
' _ "${EXPECT_VM_SSH:-}" "${EXPECT_UPDATES:-}"
