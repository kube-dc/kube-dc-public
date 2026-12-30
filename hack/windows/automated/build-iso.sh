#!/usr/bin/env bash
# build-iso.sh -- the assets ISO: everything a Windows bake installs in the guest.
#
# bake.sh uploads it to the image bucket and attaches it to the build VM as a CD, where
# bootstrap.ps1 finds each file by searching the drive letters. A ConfigMap or Secret
# cannot carry it (1 MiB), and downloads inside the build VM would make a bake depend on
# whatever upstream serves that day.
#
# Usage: [VM_SSH_GUEST_EXE=PROGRAM] hack/windows/automated/build-iso.sh OUTPUT.iso
# Needs: bash, curl, sha256sum, xorriso.
#
# VM_SSH_GUEST_EXE is the managed SSH service for Windows: the file
# /opt/vm-ssh/windows/vm-ssh-guest.exe of the platform's image builder
# (docker.io/shalb/qga-bake). bake.sh takes it from the builder the installation runs.
# Without it, VMs from the image cannot use managed SSH.
set -euo pipefail
OUT="${1:?usage: build-iso.sh OUTPUT.iso}"
HERE="$(cd "$(dirname "$0")" && pwd)"

# cloudbase-init creates the tenant's user, SSH keys, hostname and volumes in a clone.
CLOUDBASE_INIT_URL=https://www.cloudbase.it/downloads/CloudbaseInitSetup_Stable_x64.msi
CLOUDBASE_INIT_SHA256=0e7fa42e0cbc0ce7657f85730b0c6cc7afc4087a3639df0ff51a721a0be19bd5
# The release zip, not Windows' own OpenSSH: Add-WindowsCapability fetches that from
# Windows Update, which took 40 minutes on 2026-08-07 and then restarted the build VM.
OPENSSH_VERSION=v9.8.1.0p1-Preview
OPENSSH_SHA256=c7a1369cd73c8165be00c66e90291c4dd67784de7c3aa3af18c68ebedffa6ea9

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
PAYLOAD="$WORK/payload"
mkdir -p "$PAYLOAD"

fetch() {  # url file sha256
  curl -fsSL --retry 5 --retry-all-errors -o "$PAYLOAD/$2" "$1"
  local got
  got="$(sha256sum "$PAYLOAD/$2" | cut -d' ' -f1)"
  [ "$got" = "$3" ] || { echo "FATAL: $2 sha256 $got, want $3" >&2; exit 1; }
  echo "ok: $2 sha256=$got"
}
fetch "$CLOUDBASE_INIT_URL" CloudbaseInitSetup_x64.msi "$CLOUDBASE_INIT_SHA256"
echo "$CLOUDBASE_INIT_SHA256" > "$PAYLOAD/cloudbase-init.sha256"
fetch "https://github.com/PowerShell/Win32-OpenSSH/releases/download/${OPENSSH_VERSION}/OpenSSH-Win64.zip" \
  OpenSSH-Win64.zip "$OPENSSH_SHA256"
echo "$OPENSSH_SHA256" > "$PAYLOAD/openssh.sha256"

for f in bootstrap.ps1 launch-bootstrap.cmd apply-updates.ps1 install-openssh-offline.ps1 kube-dc-disks.ps1; do
  cp "$HERE/$f" "$PAYLOAD/"
done
if [ -n "${VM_SSH_GUEST_EXE:-}" ]; then
  [ "$(head -c 2 "$VM_SSH_GUEST_EXE")" = MZ ] || { echo "FATAL: $VM_SSH_GUEST_EXE is not a Windows program" >&2; exit 1; }
  cp "$VM_SSH_GUEST_EXE" "$PAYLOAD/vm-ssh-guest.exe"
  echo "ok: vm-ssh-guest.exe sha256=$(sha256sum "$PAYLOAD/vm-ssh-guest.exe" | cut -d' ' -f1)"
fi
# PowerShell 5.1 reads a script without a BOM as the ANSI code page. A typographic dash
# then ends a string early and nothing of the script runs, without any log: that cost
# three bakes. Keep the scripts ASCII, with a BOM.
for f in bootstrap.ps1 apply-updates.ps1 install-openssh-offline.ps1 kube-dc-disks.ps1; do
  [ "$(head -c 3 "$PAYLOAD/$f" | od -An -tx1 | tr -d ' \n')" = efbbbf ] \
    || { echo "FATAL: $f has no UTF-8 BOM" >&2; exit 1; }
  n="$(tail -c +4 "$PAYLOAD/$f" | LC_ALL=C tr -d '\000-\177' | wc -c)"
  [ "$n" -eq 0 ] || { echo "FATAL: $f has $n non-ASCII bytes" >&2; exit 1; }
done

xorriso -as mkisofs -J -R -V KUBEDCASSETS -o "$OUT" "$PAYLOAD" 2>&1 | tail -1
echo "assets ISO: $OUT sha256=$(sha256sum "$OUT" | cut -d' ' -f1)"
