# Windows image bake

`bake.sh` installs Windows in a build VM on the cluster your kubectl points at, seals the
disk, checks the seal and exports the image to the bucket `cdi-os-images`. Nobody has to
be at a console.

```bash
hack/windows/automated/bake.sh --version 11 --storage-class <fast-class> --updates --cleanup
```

`--version` is `11`, `2022` or `2025`. `bake.sh --help` lists the steps and the options.
"Producer 2: Windows (bake)" in `docs/platform/os-image-operations.md` says what the
cluster needs, what the image contains, and how to import, test and select it.

| File | Role |
|---|---|
| `bake.sh` | the whole bake, step by step, stops at the first failure |
| `build-iso.sh` | assets ISO: cloudbase-init, OpenSSH, the managed SSH service and the guest scripts |
| `remaster-noprompt-iso.yaml` | installer ISO that starts without a key press |
| `autounattend.xml` | answer file for Windows Setup |
| `build-vm.yaml` | build VM and its disks |
| `launch-bootstrap.cmd`, `bootstrap.ps1` | everything that happens in the guest, up to Sysprep |
| `apply-updates.ps1` | one pass of Windows updates (`--updates`) |
| `install-openssh-offline.ps1` | Win32-OpenSSH from the assets ISO |
| `kube-dc-disks.ps1` | scheduled task in the image: attached and grown disks |
| `verify-seal.sh` | the stopped disk proves that the bake sealed |
| `export-golden.yaml` | compressed qcow2 to the image bucket |
| `validate-clone.sh` | the gate: two clones, SSH, RDP, licence. Run it before you select an image |
| `replicate-golden.yaml` | copy a finished image into another cluster's bucket |

`bake.sh` does not use the other files. `classify-screen.py` and `press-any-key.sh` help
with a build VM that hangs.
