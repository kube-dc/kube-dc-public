# install-openssh-offline.ps1 -- install OpenSSH Server from the BAKED Win32-OpenSSH
# release zip instead of `Add-WindowsCapability -Online`.
#
# WHY THIS EXISTS: Add-WindowsCapability pulls the capability payload from Windows
# Update. On the 2026-08-07 bake that single call ran for 40 minutes and then
# triggered a servicing reboot -- and a reboot is fatal here, because the whole bake
# runs as a FirstLogonCommand and FirstLogonCommands DO NOT RE-RUN after a restart.
# The script died mid-flight, sysprep was never reached, and the golden disk was
# left unsealed with no way to resume.
#
# The offline zip removes the dependency entirely: no Windows Update, no servicing
# reboot, seconds instead of forty minutes, and the exact same sshd. This is what
# every image-builder pipeline does.
#
# build-iso.sh fetches the zip and checks its SHA-256, not the guest, so the bake
# stays reproducible.
param([Parameter(Mandatory = $true)][string]$ZipPath)

$ErrorActionPreference = 'Stop'
$dest = "$env:ProgramFiles\OpenSSH"

Write-Host "installing OpenSSH from $ZipPath"
if (-not (Test-Path $ZipPath)) { throw "OpenSSH zip not found at $ZipPath" }

# The release zip contains a single OpenSSH-Win64\ directory; flatten it into
# %ProgramFiles%\OpenSSH so the paths match the capability layout tenants expect.
$staging = Join-Path $env:TEMP 'openssh-stage'
if (Test-Path $staging) { Remove-Item $staging -Recurse -Force }
Expand-Archive -Path $ZipPath -DestinationPath $staging -Force
$src = Get-ChildItem $staging -Directory | Select-Object -First 1
if (-not $src) { throw 'unexpected OpenSSH zip layout -- no top-level directory' }

# A bake that resumes after a restart finds sshd running from here. Windows frees
# the files a moment after the service has stopped.
Get-Service sshd, ssh-agent -ErrorAction SilentlyContinue | Stop-Service -Force
for ($i = 0; Test-Path $dest; $i++) {
  try { Remove-Item $dest -Recurse -Force } catch { if ($i -ge 30) { throw }; Start-Sleep -Seconds 1 }
}
Move-Item -Path $src.FullName -Destination $dest -Force

Write-Host 'registering sshd + ssh-agent services'
& powershell.exe -ExecutionPolicy Bypass -NoProfile -File (Join-Path $dest 'install-sshd.ps1')
if ($LASTEXITCODE -ne 0) { throw "install-sshd.ps1 exit $LASTEXITCODE" }

Set-Service -Name sshd -StartupType Automatic
Start-Service sshd
if ((Get-Service sshd).Status -ne 'Running') { throw 'sshd did not start' }

# Default shell: PowerShell, so tenant `ssh vm "command"` behaves like everywhere else.
New-ItemProperty -Path 'HKLM:\SOFTWARE\OpenSSH' -Name DefaultShell `
  -Value "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe" `
  -PropertyType String -Force | Out-Null

# This script runs again after every restart of the build. Shortly after a start the
# firewall can refuse to answer. `Get-NetFirewallRule -Name` with the error hidden
# then looks like "no such rule", and creating the rule fails because it exists
# (Server 2022 bake, 2026-12-29). So read the whole list, where any error is a real
# one, and try again for two minutes.
function Set-InboundRule([string]$Name, [hashtable]$Create, [hashtable]$Update) {
  $deadline = (Get-Date).AddMinutes(2)
  while ($true) {
    try {
      if (Get-NetFirewallRule -ErrorAction Stop | Where-Object Name -eq $Name) {
        Set-NetFirewallRule -Name $Name -Enabled True @Update -ErrorAction Stop
      } else {
        New-NetFirewallRule -Name $Name -Enabled True -Direction Inbound -Action Allow @Create -ErrorAction Stop | Out-Null
      }
      return
    } catch {
      if ((Get-Date) -gt $deadline) { throw "firewall rule $Name`: $_" }
      Write-Host "firewall rule $Name`: $_ -- trying again"
      Start-Sleep -Seconds 5
    }
  }
}

# Windows Server 2025 ships OpenSSH in the box with this rule already present,
# limited to the Private profile. A VM NIC is Public, so widen an existing rule
# instead of skipping it, or SSH is blocked on every clone.
# The in-box rule is also bound to the in-box binary (%SystemRoot%\System32\OpenSSH\
# sshd.exe). The service this script installs runs from Program Files, so the rule
# never matched and port 22 was silently dropped on the 2026-12-09 Server pilot while
# RDP worked. Bind the rule to the binary the service actually runs.
$sshdExe = ((Get-CimInstance Win32_Service -Filter "Name='sshd'").PathName).Trim('"')
if (-not (Test-Path -LiteralPath $sshdExe)) { throw "sshd service binary not found: $sshdExe" }
Set-InboundRule 'OpenSSH-Server-In-TCP' `
  -Create @{ DisplayName = 'OpenSSH Server (sshd)'; Program = $sshdExe; Protocol = 'TCP'; LocalPort = 22; Profile = 'Any' } `
  -Update @{ Profile = 'Any'; Action = 'Allow'; Program = $sshdExe }
$ruleProgram = (Get-NetFirewallRule -Name 'OpenSSH-Server-In-TCP' | Get-NetFirewallApplicationFilter).Program
if ([Environment]::ExpandEnvironmentVariables($ruleProgram) -ne $sshdExe) {
  throw "OpenSSH firewall rule allows $ruleProgram, but sshd runs $sshdExe"
}

# ICMP so an operator can tell "VM is down" from "sshd is down".
foreach ($r in @(
    @{ n = 'ICMP-In-IPv4'; p = 'ICMPv4'; t = 8 },
    @{ n = 'ICMP-In-IPv6'; p = 'ICMPv6'; t = 128 })) {
  Set-InboundRule $r.n -Update @{ Action = 'Allow' } `
    -Create @{ DisplayName = "$($r.n) echo request"; Protocol = $r.p; IcmpType = $r.t }
}

# RDP -- tenants get a console without needing a key.
Set-ItemProperty -Path 'HKLM:\System\CurrentControlSet\Control\Terminal Server' `
  -Name fDenyTSConnections -Value 0 -Force
Enable-NetFirewallRule -DisplayGroup 'Remote Desktop' -ErrorAction SilentlyContinue

Write-Host 'OpenSSH offline install complete'
exit 0
