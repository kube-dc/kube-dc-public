# bootstrap.ps1 -- the ENTIRE in-guest build, run as ONE FirstLogonCommand.
#
# WHY ONE SCRIPT: <Order> in FirstLogonCommands does NOT serialize on modern
# Windows -- the commands can run concurrently, so sysprep could seal while
# OpenSSH/QGA/cloudbase-init were still installing (codex review CRITICAL,
# docs/prd/windows-bake-review-2026-08-06.md). A single script is strictly
# ordered and fail-closed: any step that fails writes C:\BUILD_FAILED and we do
# NOT seal, so a broken image can never be published.
#
# ORDER: drivers already loaded by Setup -> QGA -> OpenSSH -> cloudbase-init ->
#        (bake.sh --updates) Windows updates -> cleanup -> sysprep(generalize, via
#        cloudbase-init's Unattend.xml so CLONES run cloudbase-init at OOBE).
$ErrorActionPreference = 'Stop'
$log = 'C:\bootstrap.log'
# bake.sh reads this file through the guest agent, and nobody can write while the agent
# has it open. Wait for that. A line that cannot be written must never end a build:
# that stopped the Server 2025 bake of 2026-12-30 after its second round of updates.
# verify-seal.sh expects UTF-16.
function Write-BakeLog($line) {
  for ($i = 0; $i -lt 600; $i++) {
    try {
      $file = [IO.File]::Open($log, 'Append', 'Write', 'ReadWrite')
      try {
        $w = New-Object IO.StreamWriter($file, [Text.Encoding]::Unicode)
        $w.WriteLine($line)
        $w.Flush()
      } finally { $file.Dispose() }
      return
    } catch { Start-Sleep -Milliseconds 50 }
  }
}
function Log($m) {
  $line = "$(Get-Date -Format o)  $m"
  Write-BakeLog $line
  $line
}
function Die($m) {
  Log "FATAL: $m"
  Set-Content -Path 'C:\BUILD_FAILED' -Value $m -Force
  exit 1
}
function Find-OnDrives($rel) {
  # Build the path by STRING CONCATENATION, not Join-Path. Join-Path validates the
  # drive and throws "Cannot find drive. A drive with the name 'H' does not exist."
  # -- and with $ErrorActionPreference = 'Stop' that is fatal. It only bites on a
  # lookup that is NOT satisfied by an earlier drive, so it stayed hidden until the
  # 2026-08-08 bake reached the OPTIONAL apply-updates.enabled marker, which is
  # deliberately absent. Everything before it had been found on D:-G:, and the bake
  # died one step short of sealing.
  foreach ($d in @('D:','E:','F:','G:','H:','I:')) {
    $p = "$d\$rel"
    if (Test-Path -LiteralPath $p -ErrorAction SilentlyContinue) { return $p }
  }
  return $null
}

# RESUME SAFETY NET. This script runs as a FirstLogonCommand, and Windows does not
# re-run those after a restart -- so a single servicing reboot (Windows Update, a
# driver install, anything) silently ends the bake with the golden disk unsealed and
# no error anywhere. That is exactly what happened on 2026-08-07.
#
# Registering a SYSTEM scheduled task that re-launches this script at every boot
# makes a reboot survivable: the machine comes back up, the task fires without
# needing anyone to log in, and the script picks up again. Every step here is
# idempotent (service checks, Test-Path guards, MSI reinstalls), so re-running is
# safe. The task is deleted immediately before sysprep so it never reaches the
# golden image.
$resumeTask = 'kube-dc-bake-resume'
function Register-Resume($self) {
  $a = New-ScheduledTaskAction -Execute 'powershell.exe' `
    -Argument "-ExecutionPolicy Bypass -NoProfile -File `"$self`""
  $t = New-ScheduledTaskTrigger -AtStartup
  $p = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -RunLevel Highest
  $s = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries `
    -ExecutionTimeLimit ([TimeSpan]::FromHours(4))
  Register-ScheduledTask -TaskName $resumeTask -Action $a -Trigger $t -Principal $p `
    -Settings $s -Force | Out-Null
}
function Unregister-Resume {
  Unregister-ScheduledTask -TaskName $resumeTask -Confirm:$false -ErrorAction SilentlyContinue
}

try {
  Log "=== kube-dc Windows golden bootstrap ==="
  # $PSCommandPath is on the read-only assets CDROM, whose drive letter can move
  # across a reboot; copy to a fixed local path so the resume task always resolves.
  $selfLocal = 'C:\kube-dc-bootstrap.ps1'
  # On a RESUMED run we are already executing C:\kube-dc-bootstrap.ps1, and copying a
  # file onto itself is a terminating error in PowerShell -- which killed the
  # 2026-08-08 bake three seconds after the resume task correctly relaunched it.
  # The QGA installer reboots the machine, so this path is the normal one, not an
  # edge case.
  if ($PSCommandPath -ne $selfLocal) {
    Copy-Item -Path $PSCommandPath -Destination $selfLocal -Force
  }
  Register-Resume $selfLocal
  Log "resume task '$resumeTask' registered -- a servicing reboot will not lose this bake"

  # ---------- 1. QEMU guest agent (AgentConnected + guestOSInfo) ----------
  # NB: the agent ALSO needs the vioserial driver -- Setup installs it from the
  # virtio ISO (autounattend DriverPaths). Without vioserial the service runs but
  # KubeVirt never sees it: that is the exact defect of the 2026-07-09 golden.
  $ga = Find-OnDrives 'guest-agent\qemu-ga-x86_64.msi'
  if (-not $ga) { $ga = Find-OnDrives 'guest-agent\qemu-ga-x64.msi' }
  if (-not $ga) { Die 'qemu-ga MSI not found on any drive (virtio ISO missing?)' }
  Log "installing QGA from $ga"
  $p = Start-Process msiexec.exe -ArgumentList "/i `"$ga`" /qn /norestart" -Wait -PassThru
  if ($p.ExitCode -ne 0) { Die "qemu-ga MSI exit $($p.ExitCode)" }
  $svc = Get-Service QEMU-GA -ErrorAction SilentlyContinue
  if (-not $svc) { $svc = Get-Service 'QEMU Guest Agent' -ErrorAction SilentlyContinue }
  if (-not $svc) { Die 'QEMU-GA service missing after install' }
  Set-Service -Name $svc.Name -StartupType Automatic
  Start-Service -Name $svc.Name
  Log "QGA service '$($svc.Name)' running"

  # ---------- 1b. virtio-balloon STATS service (memory metrics in the UI) ----------
  # The Balloon DRIVER alone is not enough. Windows Setup installs it from the virtio
  # ISO and the device shows up healthy, but the guest reports no memory statistics --
  # so kubevirt_vmi_memory_unused_bytes never exists and the UI panel had nothing to
  # show for RAM. blnsvr is the service that publishes those stats.
  # Verified on cloud 2026-08-26 (winlocal): Balloon driver Status=OK, blnsvr.exe
  # absent, all guest memory series empty; installing blnsvr made them appear.
  # Not fatal -- a golden without memory stats is still a working VM.
  # The virtio ISO keeps a driver build per Windows release. A newer release's INF
  # does not bind on an older build (Server 2022 is build 20348, Server 2025 26100,
  # Windows 11 22000 and later), so the folders follow the running build.
  $osInfo = Get-CimInstance Win32_OperatingSystem
  $isServer = $osInfo.ProductType -ne 1
  $osBuild = [int]$osInfo.BuildNumber
  $osDirs = if ($isServer) {
    if ($osBuild -ge 26100) { @('2k25', '2k22', '2k19') } elseif ($osBuild -ge 20348) { @('2k22', '2k19') } else { @('2k19') }
  } else {
    if ($osBuild -ge 22000) { @('w11', 'w10') } else { @('w10') }
  }
  Log "virtio driver folders for build $osBuild`: $($osDirs -join ', ')"
  $bln = $null
  foreach ($os in $osDirs) {
    $bln = Find-OnDrives "Balloon\$os\amd64\blnsvr.exe"
    if ($bln) { break }
  }
  if (Get-Service BalloonService -ErrorAction SilentlyContinue) {
    # A run that goes on after a restart: the running service locks its own file.
    Log 'balloon stats service is already installed'
  } elseif (-not $bln) {
    Log 'WARNING: blnsvr.exe not found on the virtio ISO -- VM memory metrics will be unavailable'
  } else {
    Log "installing balloon stats service from $bln"
    # Keep a copy off the ISO: the ISO is detached from tenant clones, and a service
    # whose ImagePath points at a vanished drive fails to start on every boot.
    $blnLocal = Join-Path $env:SystemRoot 'blnsvr.exe'
    Copy-Item -Path $bln -Destination $blnLocal -Force
    $bp = Start-Process -FilePath $blnLocal -ArgumentList '-i' -Wait -PassThru
    if ($bp.ExitCode -ne 0) {
      Log "WARNING: blnsvr -i exit $($bp.ExitCode) -- memory metrics will be unavailable"
    } else {
      $bsvc = Get-Service BalloonService -ErrorAction SilentlyContinue
      if ($bsvc) {
        Set-Service -Name $bsvc.Name -StartupType Automatic
        Start-Service -Name $bsvc.Name -ErrorAction SilentlyContinue
        Log "balloon stats service '$($bsvc.Name)' installed and running"
      } else {
        Log 'WARNING: BalloonService missing after blnsvr -i'
      }
    }
  }

  # ---------- 1c. virtio drivers Setup did not load ----------
  # Setup loads only what the install needs (viostor, vioserial) and what it finds
  # for present devices. A disk attached to a running VM is always on the virtio-SCSI
  # bus, and without vioscsi Windows never sees it: the 2026-12-09 Server pilot
  # showed the SCSI controller as an unknown device and a hotplugged 20 GiB disk was
  # invisible. Stage the drivers into the driver store so a device that appears
  # later binds without the ISO. vioscsi is required, and viofs too when the media
  # carry the managed SSH service (2b), which reads its shares through it; the
  # others are best effort.
  $guestExe = Find-OnDrives 'vm-ssh-guest.exe'
  $required = @('vioscsi')
  if ($guestExe) { $required += 'viofs' }
  foreach ($drv in @('vioscsi', 'viofs', 'fwcfg', 'viogpudo', 'pvpanic', 'vioinput')) {
    $inf = $null
    foreach ($os in $osDirs) {
      $inf = Find-OnDrives "$drv\$os\amd64\$drv.inf"
      if ($inf) { break }
    }
    if (-not $inf) {
      if ($drv -in $required) { Die "$drv driver not found on the virtio ISO" }
      Log "WARNING: $drv driver not found on the virtio ISO"
      continue
    }
    $out = & pnputil.exe /add-driver $inf /install 2>&1 | Out-String
    # 0 = added, 3010 = added, reboot needed; 259 = nothing new for present devices.
    if ($LASTEXITCODE -notin 0, 259, 3010) {
      if ($drv -in $required) { Die "pnputil $drv exit $LASTEXITCODE`: $out" }
      Log "WARNING: pnputil $drv exit $LASTEXITCODE"
      continue
    }
    Log "driver $drv staged from $inf"
  }
  $staged = & pnputil.exe /enum-drivers 2>&1 | Out-String
  foreach ($drv in $required) {
    if ($staged -notmatch "(?i)$drv\.inf") { Die "$drv is not in the driver store after pnputil" }
  }

  # ---------- 2. OpenSSH + RDP (capabilities tenants rely on) ----------
  # From the release zip on the assets media. Windows' own OpenSSH would come from
  # Windows Update: on 2026-08-07 that took 40 minutes and then restarted the VM.
  $sshZip = Find-OnDrives 'OpenSSH-Win64.zip'
  $sshOff = Find-OnDrives 'install-openssh-offline.ps1'
  if (-not $sshZip -or -not $sshOff) { Die 'OpenSSH-Win64.zip or its installer is not on the assets media' }
  Log "installing OpenSSH from $sshZip"
  & powershell -ExecutionPolicy Bypass -NoProfile -File $sshOff -ZipPath $sshZip 2>&1 | ForEach-Object { Write-BakeLog "$_"; $_ }
  if ($LASTEXITCODE -ne 0) { Die "OpenSSH install exit $LASTEXITCODE" }
  if (-not (Get-Service sshd -ErrorAction SilentlyContinue)) { Die 'sshd service absent after install' }
  Set-Service -Name sshd -StartupType Automatic
  # Verify RDP was actually enabled (the script swallows some errors).
  $deny = (Get-ItemProperty 'HKLM:\System\CurrentControlSet\Control\Terminal Server' -Name fDenyTSConnections).fDenyTSConnections
  if ($deny -ne 0) { Die 'RDP still disabled (fDenyTSConnections != 0)' }
  # CRITICAL: Windows OpenSSH IGNORES %USERPROFILE%\.ssh\authorized_keys for any
  # account in the Administrators group -- it reads
  # C:\ProgramData\ssh\administrators_authorized_keys instead. cloudbase-init
  # writes the PER-USER file, and our tenant account (kube-dc) is an
  # Administrator, so without this the injected key lands where sshd will never
  # look and key auth silently fails (codex re-review). Disable the admin
  # override so the per-user file is authoritative for everyone.
  $sshdCfg = 'C:\ProgramData\ssh\sshd_config'
  if (-not (Test-Path $sshdCfg)) { Die "sshd_config missing at $sshdCfg" }
  $cfg = Get-Content $sshdCfg
  $cfg = $cfg | ForEach-Object {
    if ($_ -match '^\s*Match\s+Group\s+administrators') { "#$_" }
    elseif ($_ -match 'administrators_authorized_keys')    { "#$_" }
    else { $_ }
  }
  Set-Content -Path $sshdCfg -Value $cfg -Encoding ASCII -Force
  if (Select-String -Path $sshdCfg -Pattern '^\s*Match\s+Group\s+administrators' -Quiet) {
    Die 'failed to disable the administrators_authorized_keys override in sshd_config'
  }
  $sshd = "$env:ProgramFiles\OpenSSH\sshd.exe"
  if (-not (Test-Path $sshd)) { $sshd = "$env:WINDIR\System32\OpenSSH\sshd.exe" }
  & $sshd -t
  if ($LASTEXITCODE -ne 0) { Die "sshd configuration test exited $LASTEXITCODE" }
  Restart-Service sshd -ErrorAction Stop
  if ((Get-Service sshd).Status -ne 'Running') { Die 'sshd did not restart' }
  Log 'sshd_config: per-user authorized_keys now authoritative for admins'
  Log 'OpenSSH service and RDP configuration verified'

  # ---------- 2b. managed SSH ----------
  # The service that gives the people of a Project their own accounts in a VM. It
  # stops by itself on a VM that does not use managed SSH. The media carry the
  # program when the installation has managed SSH (see bake.sh).
  if ($guestExe) {
    # An error text on stderr is terminating here and reaches Die below.
    $guestVersion = (& $guestExe version 2>&1 | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or -not $guestVersion) { Die "managed SSH service version exit $LASTEXITCODE`: $guestVersion" }
    $out = & $guestExe install 2>&1 | Out-String
    if ($LASTEXITCODE -ne 0) { Die "managed SSH service install exit $LASTEXITCODE`: $out" }
    if (-not (Get-Service kube-dc-vm-ssh -ErrorAction SilentlyContinue)) { Die 'managed SSH service missing after install' }
    Restart-Service sshd -ErrorAction Stop
    if ((Get-Service sshd).Status -ne 'Running') { Die 'sshd did not restart with the managed SSH settings' }
    Log "managed SSH service $guestVersion installed"
  } else {
    Log 'no managed SSH service on the media -- VMs from this image will not offer managed SSH'
  }

  # ---------- 3. cloudbase-init (the Windows cloud-init) ----------
  # THIS is how tenants get their SSH key, password, hostname and disk growth.
  # QEMU's guest-ssh-add-authorized-keys is Unix-only, so the guest agent can
  # NEVER inject keys on Windows (codex review BLOCKER) -- cloudbase-init reads
  # the cloudInitNoCloud disk KubeVirt attaches and does it properly.
  # The MSI is on the assets ISO (build-iso.sh), not in a Secret or ConfigMap (1 MiB
  # cap) and not downloaded here: that would make the bake depend on what upstream
  # serves that day.
  $cbi = Find-OnDrives 'CloudbaseInitSetup_x64.msi'
  if (-not $cbi) { Die 'CloudbaseInitSetup_x64.msi not found on the assets media' }
  # The assets ISO records the hash that build-iso.sh checked; enforce it if present.
  $shaFile = Find-OnDrives 'cloudbase-init.sha256'
  if ($shaFile) {
    $want = (Get-Content $shaFile -Raw).Trim().ToLower()
    $got  = (Get-FileHash -Path $cbi -Algorithm SHA256).Hash.ToLower()
    if ($got -ne $want) { Die "cloudbase-init sha256 mismatch: got $got want $want" }
    Log 'cloudbase-init sha256 verified against the baked manifest'
  }
  Log "installing cloudbase-init from $cbi"
  # RUN_SERVICE_AS_LOCAL_SYSTEM: needed to create users / resize volumes.
  $p = Start-Process msiexec.exe -ArgumentList "/i `"$cbi`" /qn /norestart RUN_SERVICE_AS_LOCAL_SYSTEM=1" -Wait -PassThru
  if ($p.ExitCode -ne 0) { Die "cloudbase-init MSI exit $($p.ExitCode)" }
  $cbDir = 'C:\Program Files\Cloudbase Solutions\Cloudbase-Init'
  if (-not (Test-Path $cbDir)) { Die 'cloudbase-init install dir missing' }

  # Config: NoCloud datasource (what KubeVirt's cloudInitNoCloud disk presents),
  # create the catalog cloudUser, inject its SSH keys, set hostname, EXTEND the
  # system volume (this replaces extend-disk.ps1 -- the minimal-image model now
  # rides on cloudbase-init's own ExtendVolumesPlugin).
  #
  # The options are logdir and logfile. With log-dir and log-file, as in the images
  # up to 2026-12-27, cloudbase-init says nothing and writes no log.
  #
  # NO SetUserPasswordPlugin. KubeVirt owns the account password: it pushes the
  # <vm>-console-credentials value through the guest agent, retrying until
  # CreateUserPlugin has made the account. With NoCloud there is no password in the
  # metadata, so SetUserPasswordPlugin sets a RANDOM one -- about ten seconds after
  # KubeVirt's first successful push. The typed password then fails until KubeVirt's
  # next five-minute resync puts it back (seen on a fresh Server 2025 clone,
  # 2026-12-10: 4625 at +2 min, 4624 after the resync).
  $conf = @"
[DEFAULT]
username=kube-dc
groups=Administrators
inject_user_password=true
config_drive_raw_hhd=true
config_drive_cdrom=true
config_drive_vfat=true
bsdtar_path=$cbDir\bin\bsdtar.exe
mtools_path=$cbDir\bin\
verbose=true
logdir=$cbDir\log\
logfile=cloudbase-init.log
local_scripts_path=$cbDir\LocalScripts\
metadata_services=cloudbaseinit.metadata.services.nocloudservice.NoCloudConfigDriveService,cloudbaseinit.metadata.services.configdrive.ConfigDriveService
plugins=cloudbaseinit.plugins.common.mtu.MTUPlugin,cloudbaseinit.plugins.windows.extendvolumes.ExtendVolumesPlugin,cloudbaseinit.plugins.common.sethostname.SetHostNamePlugin,cloudbaseinit.plugins.windows.createuser.CreateUserPlugin,cloudbaseinit.plugins.common.sshpublickeys.SetUserSSHPublicKeysPlugin,cloudbaseinit.plugins.common.userdata.UserDataPlugin
allow_reboot=false
stop_service_on_exit=false
check_latest_version=false
"@
  Set-Content -Path "$cbDir\conf\cloudbase-init.conf" -Value $conf -Encoding ASCII -Force

  # THE UNATTEND PASS MUST NOT RUN SetHostNamePlugin.
  #
  # cloudbase-init runs twice: once during sysprep's specialize pass using
  # cloudbase-init-unattend.conf, and once afterwards as a service using
  # cloudbase-init.conf. Writing the SAME config to both looked harmless and was not.
  # The unattend pass set the hostname correctly -- the guest log shows
  # "Setting hostname: qga-probe" -- and then OOBE ran and generated its own random
  # DESKTOP-XXXXXXX name over the top. cloudbase-init records which plugins have
  # completed, so the later service pass SKIPPED SetHostName and the random name
  # survived. Every tenant VM came up as DESKTOP-XXXXXXX instead of its VM name
  # (observed 2026-08-10).
  #
  # The unattend pass keeps only what must happen before OOBE; everything
  # identity-related belongs to the service pass, which runs after OOBE has finished
  # renaming things.
  # ALSO: the SERVICE pass must be allowed to reboot, or moving SetHostName into it
  # achieves nothing. Windows' SetComputerNameEx does not take effect until restart,
  # and cloudbase-init's manager only restarts when allow_reboot is true -- so with
  # allow_reboot=false the plugin renames the machine, reports "reboot required", and
  # the guest keeps answering to DESKTOP-XXXXXXX until something else happens to
  # reboot it. That is the same visible bug as before, one layer deeper (codex
  # finding 3). The unattend pass keeps allow_reboot=false: rebooting mid-sysprep is
  # not something we want.
  $conf = ($conf -split "`n" | ForEach-Object {
      if ($_ -like 'allow_reboot=*') { 'allow_reboot=true' } else { $_ }
    }) -join "`n"
  Set-Content -Path "$cbDir\conf\cloudbase-init.conf" -Value $conf -Encoding ASCII -Force

  $unattendPlugins = 'cloudbaseinit.plugins.common.mtu.MTUPlugin,cloudbaseinit.plugins.windows.extendvolumes.ExtendVolumesPlugin'
  $unattendConf = ($conf -split "`n" | ForEach-Object {
      if ($_ -like 'plugins=*') { "plugins=$unattendPlugins" }
      elseif ($_ -like 'allow_reboot=*') { 'allow_reboot=false' }
      elseif ($_ -like 'logfile=*') { 'logfile=cloudbase-init-unattend.log' }
      else { $_ }
    }) -join "`n"
  Set-Content -Path "$cbDir\conf\cloudbase-init-unattend.conf" -Value $unattendConf -Encoding ASCII -Force
  Log 'cloudbase-init configured (service pass owns hostname/user/password/keys; unattend pass only MTU+extend-volumes)'

  # The cloud-config `users:` handler must not reset the password of an account
  # that already exists. The console sends `users: [{name: kube-dc, ...}]` to
  # deliver the project SSH keys; CreateUserPlugin has created kube-dc by then, and
  # KubeVirt has pushed the console password into it within seconds. Unpatched,
  # the handler then sets a RANDOM password (no `passwd` in the entry), and the
  # typed password fails until KubeVirt's five-minute resync (seen 2026-12-10:
  # KubeVirt 4724 at +4 s, cloud-config 4724 + profile logons at +11 s, 4625 on RDP).
  # Patched, an existing account's password changes only when the entry carries
  # `passwd`. Account creation, groups and SSH keys are unchanged. The MSI is pinned
  # by sha256 above, so the exact line is known; the bake fails if it is not found.
  $usersPy = "$cbDir\Python\Lib\site-packages\cloudbaseinit\plugins\common\userdataplugins\cloudconfigplugins\users.py"
  if (-not (Test-Path -LiteralPath $usersPy)) { Die "cloudbase-init users.py not found: $usersPy" }
  $py = [IO.File]::ReadAllText($usersPy)
  if ($py -notmatch "if item\.get\('passwd'\):") {   # idempotent: the bake resumes after reboots
    $setPw = '(?m)^(?<i>[ ]+)osutils\.set_user_password\(user_name, password\)(?<e>\r?)$'
    $hits = [regex]::Matches($py, $setPw).Count
    if ($hits -ne 1) { Die "cloudbase-init users.py: expected one set_user_password call, found $hits" }
    $py = [regex]::Replace($py, $setPw, {
        param($m)
        $i = $m.Groups['i'].Value; $e = $m.Groups['e'].Value
        "${i}if item.get('passwd'):$e`n${i}    osutils.set_user_password(user_name, password)$e"
      })
    [IO.File]::WriteAllText($usersPy, $py, (New-Object System.Text.UTF8Encoding($false)))
    Remove-Item -Path "$(Split-Path $usersPy)\__pycache__\users.*.pyc" -Force -ErrorAction SilentlyContinue
  }
  if ([IO.File]::ReadAllText($usersPy) -notmatch "if item\.get\('passwd'\):") { Die 'cloudbase-init users.py patch did not apply' }
  Log 'cloudbase-init cloud-config users: existing account password left to KubeVirt'

  # KubeVirt writes the Project keys into the NoCloud metadata as plain strings,
  # public-keys: {"0": "ssh-rsa ..."}. Cloudbase-Init expects an object with
  # `openssh-key` under each number, stops with an AttributeError and installs no
  # key. An ordinary Windows VM still gets its key from the user data. One with
  # managed SSH has the metadata only. Patched, both forms are read.
  $noCloudPy = "$cbDir\Python\Lib\site-packages\cloudbaseinit\metadata\services\nocloudservice.py"
  if (-not (Test-Path -LiteralPath $noCloudPy)) { Die "cloudbase-init nocloudservice.py not found: $noCloudPy" }
  $readKeys = "return [raw_ssh_keys[key].get('openssh-key') for key in raw_ssh_keys]"
  $readBoth = "return [k if isinstance(k, str) else k.get('openssh-key') for k in raw_ssh_keys.values()]"
  $py = [IO.File]::ReadAllText($noCloudPy)
  if (-not $py.Contains($readBoth)) {   # idempotent: the bake resumes after reboots
    $hits = [regex]::Matches($py, [regex]::Escape($readKeys)).Count
    if ($hits -ne 1) { Die "cloudbase-init nocloudservice.py: expected one line that reads the keys, found $hits" }
    [IO.File]::WriteAllText($noCloudPy, $py.Replace($readKeys, $readBoth), (New-Object System.Text.UTF8Encoding($false)))
    Remove-Item -Path "$(Split-Path $noCloudPy)\__pycache__\nocloudservice.*.pyc" -Force -ErrorAction SilentlyContinue
  }
  if (-not [IO.File]::ReadAllText($noCloudPy).Contains($readBoth)) { Die 'cloudbase-init nocloudservice.py patch did not apply' }
  Log 'cloudbase-init NoCloud metadata: SSH keys written as plain strings are read'

  # ---------- 4. Windows updates (bake.sh --updates) ----------
  # bake.sh asks for them with a file next to the answer file. The resume task brings
  # this script back here after every restart. The first restart comes before the first
  # update: from then on nobody is signed in, so the Store cannot update an app for the
  # one user of this VM, which makes Sysprep refuse the image.
  if (Find-OnDrives 'apply-updates.enabled') {
    $upd = Find-OnDrives 'apply-updates.ps1'
    if (-not $upd) { Die 'apply-updates.ps1 not found on the assets media' }
    $passFile = 'C:\kube-dc-update-pass'
    $pass = 0
    if (Test-Path $passFile) { $pass = [int](Get-Content $passFile) }
    $code = 3010
    if ($pass -gt 0) {
      Log "Windows updates, pass $pass"
      & powershell -ExecutionPolicy Bypass -NoProfile -File $upd 2>&1 | ForEach-Object { Write-BakeLog "$_"; $_ }
      $code = $LASTEXITCODE
    }
    if ($code -eq 3010) {
      if ($pass -ge 6) { Die 'Windows still wants to restart for updates after six passes' }
      Set-Content -Path $passFile -Value ($pass + 1) -Encoding ASCII
      Log 'restarting for Windows updates'
      Restart-Computer -Force
      exit 0
    }
    if ($code -ne 0) { Die "Windows updates exit $code -- not sealing" }
    Remove-Item $passFile -Force
    $revision = (Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion').UBR
    Log "Windows is up to date: build $osBuild.$revision"
  } else { Log 'no Windows updates requested (bake.sh --updates)' }

  # ---------- 5. cleanup BEFORE sealing ----------
  # Cached answer file: if left, clones re-run the BUILD answer at OOBE
  # (fixed hostname, AutoLogon, another sysprep) -- codex BLOCKER.
  foreach ($f in @('C:\Windows\Panther\unattend.xml','C:\Windows\Panther\autounattend.xml','C:\Windows\System32\Sysprep\unattend.xml')) {
    if (Test-Path $f) { Remove-Item $f -Force; Log "removed cached answer $f" }
  }
  # SSH host keys are generated on first sshd start -- leaving them makes EVERY
  # tenant VM share one host identity (codex CRITICAL). sshd regenerates on boot.
  Stop-Service sshd -ErrorAction SilentlyContinue
  Get-ChildItem 'C:\ProgramData\ssh\ssh_host_*' -ErrorAction SilentlyContinue | Remove-Item -Force
  Log 'removed baked SSH host keys'

  # ---------- 5a. sshd must be able to start on a CLONE ----------
  # We deliberately delete the SSH host keys before sealing (below), because a golden
  # that ships them makes EVERY tenant VM present the same host identity. But nothing
  # on Windows puts them back: unlike Linux, where the init script runs `ssh-keygen -A`
  # at boot, Win32-OpenSSH generates host keys during install-sshd.ps1 and never again.
  # A sealed image therefore has an sshd with no keys.
  #
  # Observed on cloud 2026-08-27: a v12 clone came up with RDP answering, the guest
  # agent connected and the password synchronised, but sshd never listened -- and it
  # stayed that way across a full restart. (The same image did serve SSH on stage, so
  # this is not the whole story; it IS a real fragility either way, and the fix is
  # idempotent, so it costs nothing to close.)
  #
  # A startup task, not a cloudbase-init LocalScript: LocalScriptsPlugin is not in our
  # plugin list, so scripts placed there never run. This task is written to STAY in the
  # image, unlike the bake's resume task which is removed a few lines further down.
  $ensure = 'C:\Windows\kube-dc-ensure-sshd.ps1'
  $ensureBody = @'
# Idempotent: safe to run on every boot. Regenerates the host keys a sealed golden
# does not carry, then makes sure sshd is actually running.
$ErrorActionPreference = 'SilentlyContinue'
$sshDir = "$env:ProgramData\ssh"
$keyGen = "$env:ProgramFiles\OpenSSH\ssh-keygen.exe"
if (-not (Test-Path $sshDir)) { New-Item -ItemType Directory -Path $sshDir -Force | Out-Null }
$haveKeys = Get-ChildItem "$sshDir\ssh_host_*_key" -ErrorAction SilentlyContinue
if (-not $haveKeys -and (Test-Path $keyGen)) {
  & $keyGen -A | Out-Null
  # Private host keys must not be world-readable or sshd refuses to use them.
  $fix = "$env:ProgramFiles\OpenSSH\FixHostFilePermissions.ps1"
  if (Test-Path $fix) { & powershell.exe -ExecutionPolicy Bypass -NoProfile -File $fix -Confirm:$false | Out-Null }
}
$svc = Get-Service sshd -ErrorAction SilentlyContinue
if ($svc) {
  Set-Service -Name sshd -StartupType Automatic
  if ($svc.Status -ne 'Running') { Start-Service sshd }
}
'@
  Set-Content -Path $ensure -Value $ensureBody -Encoding ASCII -Force
  $ea = New-ScheduledTaskAction -Execute 'powershell.exe' `
    -Argument "-ExecutionPolicy Bypass -NoProfile -File `"$ensure`""
  $et = New-ScheduledTaskTrigger -AtStartup
  $ep = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -RunLevel Highest
  $es = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
  Register-ScheduledTask -TaskName 'kube-dc-ensure-sshd' -Action $ea -Trigger $et `
    -Principal $ep -Settings $es -Force | Out-Null
  if (Get-ScheduledTask -TaskName 'kube-dc-ensure-sshd' -ErrorAction SilentlyContinue) {
    Log 'startup task kube-dc-ensure-sshd registered (regenerates host keys + starts sshd on clones)'
  } else {
    Die 'could not register kube-dc-ensure-sshd to generate clone host keys'
  }

  # ---------- 5a2. a clone starts its own evaluation period ----------
  # The image is an evaluation copy that was never activated. Windows gives such a
  # copy ten days, and they count from the seal, so for a clone they are over. One
  # online activation starts the real period, 90 days for Windows 11 and 180 days for
  # Windows Server. Windows does that by itself, but only once a day, about 90 seconds
  # after a start. The restart that ends a clone's set-up can cut that attempt off,
  # and until the next one Windows shuts the VM down every hour (event 1074 by
  # wlms.exe). Of two clones of the same image on 2026-12-27 one was activated after
  # three minutes and the other lost its attempt. This task tries every five minutes.
  # It needs no key and works in the clone, so the image stays neutral, and it removes
  # itself after the first success, so it never starts a second period.
  $evaluation = 'C:\Windows\kube-dc-evaluation.ps1'
  $evaluationBody = @'
# Starts the evaluation period of this VM once. Does nothing on a licensed edition.
$ErrorActionPreference = 'Stop'
$setup = Get-ItemProperty 'HKLM:\SYSTEM\Setup'
if ($setup.SystemSetupInProgress -or $setup.OOBEInProgress) { exit 0 }
$copy = Get-CimInstance SoftwareLicensingProduct -Filter "ApplicationID='55c92734-d682-4d71-983e-d6ec3f16059f' AND PartialProductKey IS NOT NULL" |
  Where-Object { $_.Description -match 'TIMEBASED_EVAL' } | Select-Object -First 1
if ($copy -and $copy.LicenseStatus -ne 1) {
  # An error, for example without Internet access, ends the script here and the
  # task tries again. Windows writes the reason to the Application log.
  Invoke-CimMethod -InputObject $copy -MethodName Activate | Out-Null
  Get-CimInstance SoftwareLicensingService | Invoke-CimMethod -MethodName RefreshLicenseStatus | Out-Null
}
Unregister-ScheduledTask -TaskName 'kube-dc evaluation' -Confirm:$false
Remove-Item -LiteralPath $PSCommandPath -Force
'@
  Set-Content -Path $evaluation -Value $evaluationBody -Encoding ASCII -Force
  $va = New-ScheduledTaskAction -Execute 'powershell.exe' `
    -Argument "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File `"$evaluation`""
  # Every five minutes, but only after a start of Windows: never in this build VM.
  $vt = New-ScheduledTaskTrigger -AtStartup
  $vt.Repetition = (New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 5)).Repetition
  $vt.Repetition.Duration = ''
  $vp = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
  $vs = New-ScheduledTaskSettingsSet -MultipleInstances IgnoreNew -ExecutionTimeLimit (New-TimeSpan -Minutes 10) `
    -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
  Register-ScheduledTask -TaskName 'kube-dc evaluation' -Action $va -Trigger $vt -Principal $vp -Settings $vs -Force | Out-Null
  $repeat = (Get-ScheduledTask -TaskName 'kube-dc evaluation').Triggers[0].Repetition
  if ($repeat.Interval -ne 'PT5M' -or $repeat.Duration) { Die 'the task kube-dc evaluation does not repeat' }
  Log 'startup task "kube-dc evaluation" registered (a clone starts its own evaluation period)'

  # ---------- 5b. remove the WinRE partition so C: CAN ACTUALLY GROW ----------
  # Windows Setup appends a Recovery partition at the END of the disk, after C:,
  # even though our answer file only asks for EFI + MSR + C:(Extend). Windows cannot
  # extend a partition past a following one, so that 600 MB partition permanently
  # caps C: at the bake size -- on EVERY clone, forever.
  #
  # Measured on cloud 2026-08-27 (winlocal, an 84.8 GiB PVC):
  #   Disk 0: 80 GB total, 62.6 GB allocated
  #     1 System 0.5 | 2 Reserved 0.1 | 3 C: 61.3 | 4 Recovery 0.6 | 17.4 GB unallocated
  #   Get-PartitionSupportedSize -DriveLetter C  ->  max = 61.3 GB (cannot grow)
  # The tenant paid for ~91 GB and could use 65.9 GB. cloudbase-init's
  # ExtendVolumesPlugin was running fine -- it had nothing it was allowed to extend.
  #
  # reagentc /disable first: that moves WinRE back into C:\Windows\System32\Recovery,
  # so removing the partition costs the recovery image, not the recovery feature.
  # Non-fatal: a golden that keeps a small C: still boots, and failing the whole bake
  # over this would be worse than shipping it.
  try {
    $reAgent = & C:\Windows\System32\reagentc.exe /disable 2>&1
    Log "reagentc /disable: $reAgent"
  } catch {
    Log "WARNING: reagentc /disable failed: $($_.Exception.Message)"
  }
  try {
    $sysDisk = (Get-Partition -DriveLetter C).DiskNumber
    $cPart   = (Get-Partition -DriveLetter C).PartitionNumber
    # Only ever touch a Recovery partition that sits AFTER C: on the SAME disk --
    # never the EFI/MSR partitions, and never anything on another disk.
    $rec = Get-Partition -DiskNumber $sysDisk |
           Where-Object { $_.Type -eq 'Recovery' -and $_.PartitionNumber -gt $cPart }
    foreach ($r in $rec) {
      Log "removing Recovery partition $($r.PartitionNumber) ($([math]::Round($r.Size/1GB,2)) GB) so C: can extend"
      Remove-Partition -DiskNumber $sysDisk -PartitionNumber $r.PartitionNumber -Confirm:$false -ErrorAction Stop
    }
    if (-not $rec) { Log 'no Recovery partition after C: -- nothing blocking growth' }
    $max = (Get-PartitionSupportedSize -DriveLetter C).SizeMax
    $cur = (Get-Partition -DriveLetter C).Size
    Log ("C: is {0:N1} GB, can now grow to {1:N1} GB" -f ($cur/1GB), ($max/1GB))
  } catch {
    Log "WARNING: could not remove the Recovery partition: $($_.Exception.Message)"
  }

  # The resume task exists only to survive a reboot DURING the bake. It must never
  # reach the golden image, or every tenant clone would boot running a bake script.
  Unregister-Resume
  Remove-Item 'C:\kube-dc-bootstrap.ps1' -Force -ErrorAction SilentlyContinue
  Log 'resume task removed -- image will not carry it'

  # BITLOCKER GATE. Windows 11 24H2 encrypts the OS volume automatically during OOBE
  # on hardware with a TPM and Secure Boot -- which every build VM has. An encrypted
  # golden is sealed to the BUILD machine's TPM: it cannot be exported, cannot be
  # inspected, and every clone from it is broken. The 2026-08-07 bake shipped exactly
  # that and it was only caught by reading raw bytes off the disk (the partition
  # began "-FVE-FS-" instead of NTFS).
  # autounattend.xml sets PreventDeviceEncryption in specialize to stop it happening.
  # This is the second line of defence: if the volume is encrypted or still
  # decrypting, refuse to seal rather than publish an unusable image.
  # Windows Server has no BitLocker cmdlets until the optional feature is
  # installed, and without the feature nothing can encrypt C:. Calling a missing
  # command is terminating even with SilentlyContinue: the 2026-12-09 Server
  # 2025 bake died here, unsealed, so look the command up first.
  $bde = $null
  if (Get-Command Get-BitLockerVolume -ErrorAction SilentlyContinue) {
    $bde = Get-BitLockerVolume -MountPoint 'C:' -ErrorAction SilentlyContinue
  }
  if ($bde) {
    if ($bde.VolumeStatus -ne 'FullyDecrypted' -or $bde.ProtectionStatus -ne 'Off') {
      Log "BitLocker active on C: (status=$($bde.VolumeStatus) protection=$($bde.ProtectionStatus)) -- decrypting"
      Disable-BitLocker -MountPoint 'C:' -ErrorAction SilentlyContinue | Out-Null
      $deadline = (Get-Date).AddMinutes(90)
      while ((Get-Date) -lt $deadline) {
        $bde = Get-BitLockerVolume -MountPoint 'C:'
        if ($bde.VolumeStatus -eq 'FullyDecrypted') { break }
        Log "  decrypting: $($bde.EncryptionPercentage)% encrypted"
        Start-Sleep -Seconds 60
      }
    }
    $bde = Get-BitLockerVolume -MountPoint 'C:'
    if ($bde.VolumeStatus -ne 'FullyDecrypted') {
      Die "C: is still $($bde.VolumeStatus) -- refusing to seal an encrypted golden"
    }
    Log 'BitLocker verified off -- C: fully decrypted'
  } else {
    Log 'BitLocker cmdlets unavailable -- assuming no device encryption'
  }

  # ---------- 6. seal ----------
  # Use cloudbase-init's OWN Unattend.xml: it wires cloudbase-init into the
  # clone's oobeSystem pass, so a tenant clone boots straight into
  # cloudbase-init (no OOBE prompt, no answer file of ours to maintain).
  $unattend = "$cbDir\conf\Unattend.xml"
  if (-not (Test-Path $unattend)) { Die "cloudbase-init Unattend.xml missing at $unattend" }

  # SetSetupComplete.cmd -- WITHOUT THIS THE SERVICE RACES OOBE AND THE HOSTNAME IS LOST.
  #
  # Proven on the 2026-08-17 gate run. The guest log shows cloudbase-init doing exactly
  # the right thing and losing anyway:
  #     16:32:07  Executing plugin 'SetHostNamePlugin'
  #     16:32:07  Plugins execution done          <- a SECOND concurrent process
  #     16:32:07  Setting hostname: win-gate-3678
  #     16:32:08  Rebooting
  #     16:34:34  Plugins execution done          <- post-reboot; SetHostName already done
  # It set the right name four minutes into boot, BEFORE OOBE had finished, and rebooted.
  # OOBE then completed and stamped its own DESKTOP-XXXXXXX over the top. Because
  # cloudbase-init records completed plugins, SetHostName never ran again to correct it --
  # so every tenant VM came up misnamed while the logs looked perfect.
  #
  # The upstream installer's helper is what sequences this: it flips the service to
  # demand-start and writes a SetupComplete.cmd that re-enables and starts it AFTER
  # Windows Setup finishes. Running the MSI quietly and invoking sysprep by hand (as we
  # do) skips that step entirely. Three of my own fixes -- moving SetHostName to the
  # service pass, then allowing that pass to reboot -- were both correct and both
  # insufficient, because the ordering was never established in the first place.
  $setupComplete = "$cbDir\bin\SetSetupComplete.cmd"
  if (-not (Test-Path $setupComplete)) { Die "SetSetupComplete.cmd missing at $setupComplete -- cannot guarantee cloudbase-init runs after OOBE" }
  Log 'running SetSetupComplete.cmd so cloudbase-init runs AFTER Windows Setup, not alongside it'
  & cmd.exe /c "`"$setupComplete`"" 2>&1 | ForEach-Object { Write-BakeLog "$_"; $_ }
  if ($LASTEXITCODE -ne 0) { Die "SetSetupComplete.cmd exit $LASTEXITCODE" }
  # Verify it actually took: the helper leaves the service demand-start and drops a
  # SetupComplete.cmd under Setup\Scripts. Assert both rather than trusting exit 0.
  $cbSvc = Get-Service cloudbase-init -ErrorAction SilentlyContinue
  if (-not $cbSvc) { Die 'cloudbase-init service missing after SetSetupComplete.cmd' }
  if ($cbSvc.StartType -ne 'Manual') {
    Die "cloudbase-init StartType is $($cbSvc.StartType), expected Manual -- SetSetupComplete.cmd did not take, so the service will race OOBE again"
  }
  $scScript = 'C:\Windows\Setup\Scripts\SetupComplete.cmd'
  if (-not (Test-Path $scScript)) { Die "$scScript absent -- nothing will re-enable cloudbase-init after Setup" }
  Log "cloudbase-init sequenced post-OOBE (StartType=Manual, $scScript present)"
  # First-boot settings Sysprep would undo if they were made here. SetupComplete.cmd
  # runs as SYSTEM after OOBE and BEFORE the logon screen.
  # - Built-in Administrator: generalize gives it a blank password that must change,
  #   so on Server the console invited whoever opened it first to claim an admin
  #   desktop (2026-12-09 pilot). The tenant account is the one Cloudbase-Init
  #   creates; disable -500 so the console offers only that account.
  # - SAN policy: Server keeps new shared disks offline (OfflineShared), so a disk
  #   attached later stayed offline. OnlineAll brings it online; formatting stays
  #   the tenant's choice, because a RAW disk may hold data Windows cannot read.
  $firstBoot = 'C:\Windows\Setup\Scripts\kube-dc-firstboot.ps1'
  Set-Content -Path $firstBoot -Encoding ASCII -Value @'
$log = 'C:\Windows\Temp\kube-dc-firstboot.log'
function Note($m) { Add-Content -Path $log -Value ("{0:u} {1}" -f (Get-Date), $m) }
try {
  Get-LocalUser | Where-Object { $_.SID.Value.EndsWith('-500') } | Disable-LocalUser
  Note 'built-in Administrator disabled'
} catch { Note "Administrator disable failed: $_" }
try {
  Set-StorageSetting -NewDiskPolicy OnlineAll
  Note 'SAN policy OnlineAll'
} catch { Note "SAN policy failed: $_" }
'@
  $hook = "powershell.exe -NoProfile -ExecutionPolicy Bypass -File `"$firstBoot`""
  $existing = Get-Content -Path $scScript -Raw
  if ($existing -notmatch [regex]::Escape($firstBoot)) {
    Set-Content -Path $scScript -Encoding ASCII -Value ("$hook`r`n" + $existing)
  }
  if ((Get-Content -Path $scScript -TotalCount 1) -ne $hook) { Die 'first-boot hook is not the first line of SetupComplete.cmd' }
  Log 'first-boot hook installed (disable built-in Administrator, SAN policy OnlineAll)'

  # Disks: a SYSTEM task brings attached disks online, formats provably blank ones
  # and extends volumes whose disk grew (see kube-dc-disks.ps1). Without it a disk
  # attached in the console stayed offline and uninitialized, and an expanded disk
  # kept its old volume size until someone opened Disk Management.
  $disksSrc = Find-OnDrives 'kube-dc-disks.ps1'
  if (-not $disksSrc) { Die 'kube-dc-disks.ps1 not found on the assets media' }
  $disksDir = 'C:\ProgramData\kube-dc'
  New-Item -ItemType Directory -Force -Path $disksDir | Out-Null
  $disksScript = Join-Path $disksDir 'kube-dc-disks.ps1'
  Copy-Item -Path $disksSrc -Destination $disksScript -Force
  $disksAction = New-ScheduledTaskAction -Execute 'powershell.exe' `
    -Argument "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File `"$disksScript`""
  $disksEvery = New-ScheduledTaskTrigger -Once -At (Get-Date).Date -RepetitionInterval (New-TimeSpan -Minutes 1)
  $disksTriggers = @((New-ScheduledTaskTrigger -AtStartup), $disksEvery)
  $disksSettings = New-ScheduledTaskSettingsSet -MultipleInstances IgnoreNew -StartWhenAvailable `
    -ExecutionTimeLimit (New-TimeSpan -Minutes 10) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
  $disksPrincipal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
  Register-ScheduledTask -TaskName 'kube-dc disks' -Action $disksAction -Trigger $disksTriggers `
    -Settings $disksSettings -Principal $disksPrincipal -Force | Out-Null
  $disksTask = Get-ScheduledTask -TaskName 'kube-dc disks'
  # An empty repetition duration means "indefinitely"; some builds default to one day.
  $rep = $disksTask.Triggers | Where-Object { $_.Repetition.Interval } | Select-Object -First 1
  if (-not $rep) { Die 'kube-dc disks task has no repeating trigger' }
  if ($rep.Repetition.Duration) {
    $rep.Repetition.Duration = ''
    Set-ScheduledTask -InputObject $disksTask | Out-Null
  }
  Log 'scheduled task "kube-dc disks" installed (online, format blank, extend)'
  # Cloudbase-Init creates the tenant account on a clone. Strip any fallback
  # account left by an earlier bootstrap and retire the unattended setup password.
  $fallback = Get-LocalUser -Name 'kube-dc' -ErrorAction SilentlyContinue
  if ($fallback) { Remove-LocalUser -SID $fallback.SID }
  $buildAdmin = Get-LocalUser | Where-Object { $_.SID.Value.EndsWith('-500') }
  if (-not $buildAdmin) { Die 'built-in setup administrator was not found' }
  $random = New-Object byte[] 48
  $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
  try {
    $rng.GetBytes($random)
    $retiredPassword = ConvertTo-SecureString (('aA1!' + [Convert]::ToBase64String($random))) -AsPlainText -Force
    Set-LocalUser -SID $buildAdmin.SID -Password $retiredPassword
  } finally {
    if ($retiredPassword) { $retiredPassword.Dispose() }
    [Array]::Clear($random, 0, $random.Length)
    $rng.Dispose()
  }
  $winlogon = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon'
  Set-ItemProperty -Path $winlogon -Name AutoAdminLogon -Value '0'
  if ((Get-ItemProperty -Path $winlogon).PSObject.Properties['DefaultPassword']) {
    Remove-ItemProperty -Path $winlogon -Name DefaultPassword
  }
  Log 'removed fallback tenant account and retired setup credentials'

  # Windows Server 2025 Sysprep rejects a quoted /unattend path with spaces
  # ("C:\Program Files\...") and only shows its usage dialog, so the
  # 2026-12-09 bake waited on that dialog, unsealed, for hours. Windows 11
  # accepts it. Hand Sysprep a copy at a path with no spaces, unquoted.
  $sealUnattend = 'C:\Windows\Temp\kube-dc-unattend.xml'
  Copy-Item -Path $unattend -Destination $sealUnattend -Force
  # A clone starts with its own log, without lines of the build machine.
  Remove-Item "$cbDir\log\*" -Force -ErrorAction SilentlyContinue
  # An error message can quote the user data, so only SYSTEM and administrators read the logs.
  & icacls.exe "$cbDir\log" /inheritance:r /grant '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' | Out-Null
  if ($LASTEXITCODE -ne 0) { Die "cannot restrict the cloudbase-init log directory: icacls $LASTEXITCODE" }
  # Sysprep refuses an image with an app that is installed for one user and not provided
  # for all. Windows updates bring such apps while nobody is signed in: Copilot stopped
  # the Windows 11 bake of 2026-12-28.
  $provided = @((Get-AppxProvisionedPackage -Online).DisplayName)
  foreach ($app in @(Get-AppxPackage -AllUsers | Where-Object {
      $_.SignatureKind -ne 'System' -and -not $_.IsFramework -and -not $_.NonRemovable -and $provided -notcontains $_.Name })) {
    try {
      Remove-AppxPackage -Package $app.PackageFullName -AllUsers
      Log "removed the app $($app.PackageFullName), which only one user had"
    } catch { Log "WARNING: could not remove the app $($app.PackageFullName): $($_.Exception.Message)" }
  }
  Log 'sysprep /generalize /oobe /shutdown with the cloudbase-init unattend'
  Set-Content -Path 'C:\BUILD_OK' -Value @('kube-dc-windows-seal-v2', (Get-Date -Format o)) -Encoding ASCII -Force
  # Without /quiet Sysprep reports an error in a message box that nobody sees, and the
  # bake waits forever. With it the exit code is 0 after an error too, so ask Windows
  # whether the image is sealed.
  $sysprep = Start-Process -FilePath 'C:\Windows\System32\Sysprep\sysprep.exe' `
    -ArgumentList "/generalize /oobe /shutdown /quiet /unattend:$sealUnattend" -PassThru -Wait
  $state = (Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Setup\State').ImageState
  if ($sysprep.ExitCode -ne 0 -or $state -ne 'IMAGE_STATE_GENERALIZE_RESEAL_TO_OOBE') {
    $why = Get-Content 'C:\Windows\System32\Sysprep\Panther\setuperr.log' -ErrorAction SilentlyContinue |
      Where-Object { $_ -match ', Error ' } | Select-Object -First 1
    Die "sysprep exited $($sysprep.ExitCode) and left the image in state ${state}: $why"
  }
} catch {
  Die $_.Exception.Message
}
