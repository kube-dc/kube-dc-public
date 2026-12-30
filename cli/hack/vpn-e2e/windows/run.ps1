# kube-dc vpn connect and its service on a real Windows 11, against the cloud of
# cloud/main.go. Run it as an administrator (SSH will do) on a machine for
# tests, while an ordinary account is signed in at its screen: that person
# connects. That account can change what this script then runs, so use a machine
# with nothing else on it. kube-dc.exe, wintun.dll and, for "rest", kube-dc-new.exe are
# beside this file.
#
#   run.ps1 -Cloud <address of the cloud> -Person <account> -Part <part>
#
# Parts, in this order: setup, connect, clash, kill, end, network, networked,
# rest. "network" returns before it is over: wait a minute. "restart" leaves
# the VPN on for a restart by the caller, and "restarted" looks afterwards.
# Each prints ok or FAIL lines and ends with 1 after a FAIL.
param([Parameter(Mandatory)][string]$Cloud, [Parameter(Mandatory)][string]$Person, [Parameter(Mandatory)][string]$Part)
$ErrorActionPreference = 'Stop'; $ProgressPreference = 'SilentlyContinue'
$dir = $PSScriptRoot; $work = "C:\Users\Public\vpn-e2e"; $exe = "$work\kube-dc.exe"; $link = 'kube-dc-vpn'
$base = "$env:ProgramFiles\Kube-DC VPN"
# The service's folder of the version that is installed.
function Own { @(Get-ChildItem -Directory -ErrorAction SilentlyContinue $base)[-1].FullName }
$nrpt = 'HKLM:\SYSTEM\CurrentControlSet\Services\Dnscache\Parameters\DnsPolicyConfig'
$script:failed = 0

function Ok($what) { "ok    $what" }
function Bad($what, $why) { $script:failed = 1; "FAIL  $what$(if ($why) { ": $why" })" }
function Check($what, [scriptblock]$do) { $e = ''; try { $r = & $do } catch { $r = $false; $e = "$_" }; if ($r) { Ok $what } else { Bad $what $e } }
function Refused($what, [scriptblock]$do) { try { $r = & $do } catch { $r = $false }; if ($r) { Bad $what } else { Ok $what } }
function Within($seconds, $what, [scriptblock]$do) {
  $watch = [Diagnostics.Stopwatch]::StartNew()
  while ($watch.Elapsed.TotalSeconds -lt $seconds) { try { if (& $do) { return Ok "$what ($([Math]::Round($watch.Elapsed.TotalSeconds, 1)) s)" } } catch {}; Start-Sleep -Milliseconds 200 }
  Bad $what
}
function Control($what) { (Invoke-WebRequest -UseBasicParsing "http://${Cloud}:8080/control/$what").Content }
# Whether a program ends well; Windows PowerShell stops at a native program's error output.
function Quiet($program) { $ErrorActionPreference = 'Continue'; & $program @args *> $null; $LASTEXITCODE -eq 0 }
function CloudLog { Control log }

# A command of an account, with its output in $work\<name>.txt. Interactive:
# in the session at the screen, without administrator rights.
function Task($name, $command, $user = $Person, $logon = 'Interactive', [switch]$Wait) {
  cmd.exe /c "schtasks.exe /Delete /TN vpn-$name /F >nul 2>nul"
  $out = "$work\$name.txt"; Remove-Item -Force -ErrorAction SilentlyContinue $out, "$out.err", "$out.done"
  Set-Content -Encoding ASCII "$work\$name.cmd" "@echo off`r`n$command >`"$out`" 2>`"$out.err`"`r`necho %errorlevel% >`"$out.done`""
  $action = New-ScheduledTaskAction -Execute 'cmd.exe' -Argument "/c `"$work\$name.cmd`"" -WorkingDirectory $work
  $set = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
  Register-ScheduledTask -TaskName "vpn-$name" -Action $action -Settings $set -Principal (New-ScheduledTaskPrincipal -UserId $(if ($logon -eq 'ServiceAccount') { $user } else { "$env:COMPUTERNAME\$user" }) -LogonType $logon -RunLevel Limited) -Force | Out-Null
  Start-ScheduledTask -TaskName "vpn-$name"
  if ($Wait) {
    for ($i = 0; $i -lt 300 -and -not (Test-Path "$out.done"); $i++) { Start-Sleep -Milliseconds 100 }
    (Get-Content -Raw -ErrorAction SilentlyContinue $out) + (Get-Content -Raw -ErrorAction SilentlyContinue "$out.err")
  }
}
# connect ends when its standard input closes: that is held by a ping.
function Connect { Task connect "ping -n 100000 127.0.0.1 -w 1000 2>nul | findstr /b nothing | `"$exe`" vpn connect -o json" }
function HangUp { Get-CimInstance Win32_Process -Filter "Name='ping.exe'" | Where-Object { $_.CommandLine -like '*100000*' } | ForEach-Object { Stop-Process -Force $_.ProcessId } }
function Last { (Get-Content -ErrorAction SilentlyContinue "$work\connect.txt" | Select-Object -Last 1) }
function State($s) { (Last) -like "*`"state`":`"$s`"*" }
function Code($c) { (Last) -like "*`"code`":`"$c`"*" }
function Rules { @(Get-ChildItem -ErrorAction SilentlyContinue $nrpt | Where-Object { $_.PSChildName -like '{6b646376-706e-4a1c-9d2e-5f3b0c71a8*' }) }
function Up { [bool](Get-NetAdapter -ErrorAction SilentlyContinue -IncludeHidden -Name $link) }
function NoTunnel { -not (Up) -and @(Rules).Count -eq 0 -and -not (Get-NetRoute -ErrorAction SilentlyContinue -DestinationPrefix 10.0.10.0/24) }
function Running { @(Get-CimInstance Win32_Process -Filter "Name='kube-dc.exe'" | Where-Object { $_.CommandLine -like '*vpn connect*' }) }
function Web($name) { (curl.exe -fs -m 3 "http://$name/") -like '*from*' }
function Resolves($name) { (Resolve-DnsName -ErrorAction SilentlyContinue -Type A -DnsOnly $name).IPAddress }
function Finds($what, $line, $code) {
  $r = (Task check "`"$exe`" vpn check -o json" -Wait | ConvertFrom-Json).checks | Where-Object result -eq 'problem'
  $got = ($r | ForEach-Object { "$($_.id) $($_.code)" }) -join ', '
  if ($got -eq "$line $code") { Ok "vpn check: $what" } else { Bad "vpn check: $what" $got }
}

switch ($Part) {
  'setup' {
    New-Item -ItemType Directory -Force $work | Out-Null; icacls.exe $work /grant '*S-1-5-32-545:(OI)(CI)M' | Out-Null
    Copy-Item -Force "$dir\kube-dc.exe", "$dir\wintun.dll" $work
    [IO.File]::WriteAllText("$work\ca.crt", (Control ca)); Import-Certificate -FilePath "$work\ca.crt" -CertStoreLocation Cert:\LocalMachine\Root | Out-Null
    Get-NetAdapter -Physical | Set-DnsClientServerAddress -ServerAddresses $Cloud; Clear-DnsClientCache
    # The stored sign-in and context of kube-dc login, made by the person.
    Set-Content -Encoding ASCII "$work\signin.ps1" (@'
$server = 'https://kube-api.test.example:6443'
$later = [DateTime]::UtcNow.AddHours(5); $end = $later.ToString('yyyy-MM-ddTHH:mm:ssZ')
$token = (Invoke-WebRequest -UseBasicParsing 'http://CLOUD:8080/control/token').Content
$rec = [ordered]@{server=$server;keycloak_url='https://login.test.example';realm='acme';client_id='kube-dc';access_token=$token;refresh_token='r';access_token_expiry=$end;refresh_token_expiry=$end;user=@{email='';org='acme';groups=@();namespaces=@()};generation='g1';created_at=$end;updated_at=$end}
$d = "$env:USERPROFILE\.kube-dc\credentials"; New-Item -ItemType Directory -Force $d, "$env:USERPROFILE\.kube" | Out-Null
$sum = ([Security.Cryptography.SHA256]::Create().ComputeHash([Text.Encoding]::UTF8.GetBytes($server)) | ForEach-Object { $_.ToString('x2') }) -join ''
[IO.File]::WriteAllText("$d\$($sum.Substring(0,16))-acme.json", ($rec | ConvertTo-Json -Depth 5))
$cfg = [ordered]@{apiVersion='v1';kind='Config';'current-context'='kube-dc/test.example/acme/dev';clusters=@(@{name='c';cluster=@{server=$server}});users=@(@{name='u';user=@{}});contexts=@(@{name='kube-dc/test.example/acme/dev';context=@{cluster='c';user='u';namespace='acme-dev'}})}
[IO.File]::WriteAllText("$env:USERPROFILE\.kube\config", ($cfg | ConvertTo-Json -Depth 6))
'SIGNED_IN'
'@.Replace('CLOUD', $Cloud))
    $said = Task signin "powershell.exe -NoProfile -ExecutionPolicy Bypass -File $work\signin.ps1" -Wait
    if ($said -like '*SIGNED_IN*') { Ok 'the person is at the screen and has a sign-in' } else { Bad 'the person is at the screen and has a sign-in' $said; exit 1 }
    if (Test-Path $base) { [void](Quiet $exe vpn service uninstall) }
    Finds 'no service' service ServiceMissing
    Connect; Within 15 'without the service: ServiceMissing' { Code ServiceMissing }; HangUp
    Move-Item $work\wintun.dll $work\w.dll; Refused 'no install without wintun.dll' { Quiet $exe vpn service install }
    Set-Content $work\wintun.dll 'MZ'; Refused 'nor with another file in its place' { Quiet $exe vpn service install }
    Move-Item -Force $work\w.dll $work\wintun.dll
    Refused 'and nothing was made' { (Test-Path $base) -or (Get-Service -ErrorAction SilentlyContinue $link) }
    Check 'the service installs' { Quiet $exe vpn service install }
    $own = Own
    Check 'it runs as the system from its own folder' { $s = Get-CimInstance Win32_Service -Filter "Name='$link'"; $s.State -eq 'Running' -and $s.StartName -eq 'LocalSystem' -and $s.StartMode -eq 'Auto' -and $s.PathName -eq "`"$own\kube-dc.exe`" vpn service run" }
    Check 'the folder and its files are the administrators''' {
      -not (Get-ChildItem -Recurse $base | ForEach-Object { $_.FullName } | Where-Object { (Get-Acl $_).Owner -ne 'BUILTIN\Administrators' }) -and (Get-Acl $base).Owner -eq 'BUILTIN\Administrators' }
    $said = Task write "(echo x >`"$own\x.dll`") & (echo x >>`"$own\kube-dc.exe`") & del `"$own\wintun.dll`" & sc.exe stop $link & sc.exe config $link start= disabled & echo tried" -Wait
    Check 'an ordinary person can change neither' { $said -like '*tried*' -and @(Get-ChildItem $own).Count -eq 2 -and (Get-Service $link).Status -eq 'Running' -and (Get-FileHash $own\kube-dc.exe).Hash -eq (Get-FileHash $exe).Hash }
    Check 'the person sees that it is current' { (Task status "`"$exe`" vpn service status -o json" -Wait | ConvertFrom-Json).current }
  }
  'connect' {
    $before = (Get-NetRoute -DestinationPrefix 0.0.0.0/0 | ForEach-Object { "$($_.NextHop) $($_.InterfaceAlias)" }) -join ';'
    Connect; Within 60 'an ordinary person connects' { State connected }
    if ($script:failed) { "last line: $(Last)"; Get-WinEvent -ErrorAction SilentlyContinue -MaxEvents 8 -FilterHashtable @{LogName='Application';ProviderName=$link} | ForEach-Object { $_.Message }; exit 1 }
    Check 'a Project address answers' { Web 10.0.10.9 }
    Check 'a Project name answers' { Web web.acme-dev.svc.cluster.local }
    Check 'its short form answers' { Web web.acme-dev.svc }
    Check 'a public name still resolves' { (Resolves www.test.example) -eq '192.0.2.80' }
    Check 'the default route is the same' { ((Get-NetRoute -DestinationPrefix 0.0.0.0/0 | ForEach-Object { "$($_.NextHop) $($_.InterfaceAlias)" }) -join ';') -eq $before }
    Check 'only the gateway''s routes' { $r = (Get-NetRoute -AddressFamily IPv4 -InterfaceAlias $link | Where-Object { $_.DestinationPrefix -notmatch '^(224|255|172\.29\.0\.2)|\.255/32$' } | ForEach-Object DestinationPrefix | Sort-Object) -join ' '; if ($r -ne '10.0.10.0/24 10.96.0.0/12 172.29.0.1/32') { throw $r }; $true }
    $log = CloudLog
    Refused 'Project names are not asked elsewhere' { $log -match 'dns public .*acme-dev\.svc' }
    Refused 'public names are not asked in the VPN' { $log -match 'dns vpn .*(example|microsoft|windows)' }
    New-NetFirewallRule -DisplayName vpn-e2e -Direction Inbound -Action Allow -Protocol Any -ErrorAction SilentlyContinue | Out-Null
    $l = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Any, 8081); $l.Start()
    $got = Control reach; $l.Stop()
    Check 'the gateway can neither connect to this computer nor ping it' { if ($got -ne 'tcp=false ping=false') { throw $got }; $true }
    Remove-NetFirewallRule -DisplayName vpn-e2e
    Check 'one connection per person' { (Task second "`"$exe`" vpn connect -o json <nul" -Wait) -like '*AlreadyConnected*' }
    # Another account with no session of its own: the pipe does not open for it.
    # One whose session is not at the screen is asked in "rest".
    $b = New-Object byte[] 24; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); $secret = 'Aa1' + [Convert]::ToBase64String($b)
    if (-not (Get-LocalUser other -ErrorAction SilentlyContinue)) { New-LocalUser other -NoPassword | Out-Null; Add-LocalGroupMember -SID S-1-5-32-545 -Member other }
    Add-LocalGroupMember -ErrorAction SilentlyContinue -SID S-1-5-32-559 -Member other # may run tasks
    Set-LocalUser other -Password (ConvertTo-SecureString $secret -AsPlainText -Force)
    Set-Content -Encoding ASCII "$work\ask.ps1" @'
try {
  $p = New-Object IO.Pipes.NamedPipeClientStream('.', 'ProtectedPrefix\Administrators\kube-dc-vpn', 'InOut', 'None', 'Identification')
  $p.Connect(5000); $w = New-Object IO.StreamWriter($p); $w.WriteLine('{"version":1}'); $w.Flush()
  $said = (New-Object IO.StreamReader($p)).ReadLine()
} catch { $said = $_.Exception.InnerException.GetType().Name }
"$(whoami.exe) $said"
'@
    Remove-Item -ErrorAction SilentlyContinue "$work\ask.txt"; Unregister-ScheduledTask -Confirm:$false -ErrorAction SilentlyContinue vpn-ask
    Register-ScheduledTask vpn-ask -Force -Settings (New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries) -User "$env:COMPUTERNAME\other" -Password $secret -Action (New-ScheduledTaskAction -Execute cmd.exe -Argument "/c powershell.exe -NoProfile -ExecutionPolicy Bypass -File $work\ask.ps1 >$work\ask.txt") | Start-ScheduledTask
    Within 30 'another account is refused' { (Get-Content -Raw -ErrorAction SilentlyContinue "$work\ask.txt") -like '*\other UnauthorizedAccessException*' }
    Unregister-ScheduledTask -Confirm:$false vpn-ask; $secret = $null
    Check 'the VPN goes on' { (State connected) -and (Web 10.0.10.9) }
    Check 'no key in the output or the log' { -not (((Get-Content -Raw $work\connect.txt) + ((Get-WinEvent -ErrorAction SilentlyContinue -FilterHashtable @{LogName='Application';ProviderName=$link} | ForEach-Object Message) -join "`n")) -match '[A-Za-z0-9+/]{43}=') }
    $r = Task check "`"$exe`" vpn check -o json" -Wait
    Check 'vpn check: all is well' { $c = $r | ConvertFrom-Json; if (-not $c.ok -or ($c.checks | Where-Object result -ne 'ok')) { throw $r }; $true }
    Refused 'and no key or token in it' { $r -match '[A-Za-z0-9+/]{43}=|eyJ' }
  }
  'clash' {
    $nic = (Get-NetAdapter -Physical | Where-Object Status -eq Up | Select-Object -First 1).Name
    New-NetRoute -DestinationPrefix 10.0.10.128/25 -InterfaceAlias $nic -NextHop (Get-NetRoute -DestinationPrefix 0.0.0.0/0).NextHop -PolicyStore ActiveStore | Out-Null
    Finds 'another VPN' otherConnections OtherConnection
    Remove-NetRoute -Confirm:$false -DestinationPrefix 10.0.10.128/25
    # A second network on the same card, beside what DHCP gave it.
    [void](Quiet netsh.exe interface ipv4 set interface $nic dhcpstaticipcoexistence=enabled)
    [void](Quiet netsh.exe interface ipv4 add address $nic 10.0.10.77 255.255.255.0)
    Within 20 'a local network with a Project''s addresses is reported' { (Last) -like '*"project":"dev","reason":"LocalNetwork"*' }
    Check 'and keeps them' { (Find-NetRoute -RemoteIPAddress 10.0.10.5 | Select-Object -Last 1).InterfaceAlias -eq $nic }
    Check 'the other addresses stay' { (Find-NetRoute -RemoteIPAddress 10.96.0.10 | Select-Object -Last 1).InterfaceAlias -eq $link }
    Finds 'a local network' addresses AddressClash
    [void](Quiet netsh.exe interface ipv4 delete address $nic 10.0.10.77)
    Within 20 'without it the Project is back' { Web 10.0.10.9 }
    $k = "$nrpt\{0F0E0D0C-0000-4000-8000-0000000000AA}"; New-Item -Force $k | Out-Null
    Set-ItemProperty $k Name ([string[]]'.acme-dev.svc') -Type MultiString; Set-ItemProperty $k GenericDNSServers '192.0.2.53'; Set-ItemProperty $k ConfigOptions 8 -Type DWord; Set-ItemProperty $k Version 2 -Type DWord
    Finds 'another program has the names' names NamesTaken
    Remove-Item $k
    $kept = Rules | Select-Object -First 1; reg.exe export "$($kept.Name)" $work\rule.reg /y | Out-Null; Remove-Item "$nrpt\$($kept.PSChildName)"
    Finds 'names taken away' names NamesLost
    [void](Quiet reg.exe import $work\rule.reg); Check 'and back' { (Task check "`"$exe`" vpn check -o json" -Wait | ConvertFrom-Json).ok }
  }
  'kill' {
    $id = (Get-CimInstance Win32_Service -Filter "Name='$link'").ProcessId; Stop-Process -Force -Id $id
    Within 5 'a killed service takes the interface with it' { -not (Up) }
    Within 30 'Windows starts it again and connect connects again' { (Web web.acme-dev.svc.cluster.local) -and (State connected) }
    Check 'as another process' { $n = (Get-CimInstance Win32_Service -Filter "Name='$link'").ProcessId; $n -and $n -ne $id }
    Stop-Process -Force -Id (Running | Select-Object -First 1).ProcessId
    Within 5 'connect ended from Task Manager leaves nothing' { NoTunnel }
    HangUp; Connect; Within 60 'the next one frees the device and connects' { State connected }
    Check 'a Project name answers' { Web web.acme-dev.svc.cluster.local }
  }
  'end' {
    [void](Control silent)
    Check 'a silent gateway leaves public names alone' { (Resolves www.test.example) -eq '192.0.2.80' }
    Finds 'a silent gateway' gatewayAnswers NoAnswer
    [void](Control answers)
    HangUp; Within 20 'closing its input ends connect' { @(Running).Count -eq 0 }
    Check 'it says so' { State disconnected }
    Check 'nothing is left' { NoTunnel }
    $log = CloudLog
    Check 'every device made so far is revoked' { ([regex]::Matches($log, 'api POST /devices\n')).Count -eq ([regex]::Matches($log, 'api DELETE')).Count }
  }
  'network' {
    if (-not (State connected)) { HangUp; Connect; Within 60 'connected' { State connected } }
    # In the background: this session may go away with the network.
    $nic = (Get-NetAdapter -Physical | Where-Object Status -eq Up | Select-Object -First 1).Name
    Set-Content -Encoding ASCII "$work\away.ps1" "Start-Sleep 3; Disable-NetAdapter -Confirm:`$false -Name '$nic'; Start-Sleep 40; Enable-NetAdapter -Confirm:`$false -Name '$nic'"
    Task away "powershell.exe -NoProfile -ExecutionPolicy Bypass -File $work\away.ps1" 'SYSTEM' 'ServiceAccount'
    'the network goes away for 40 seconds now'
  }
  'networked' {
    Within 60 'after the network was away the Project answers again' { Web web.acme-dev.svc.cluster.local }
    Within 30 'and it says connected' { State connected }
  }
  'rest' {
    if (-not (State connected)) { Connect; Within 60 'connected' { State connected } }
    if (Test-Path $dir\kube-dc-new.exe) {
      $was = Own
      New-Item -ItemType Directory -Force $work\new | Out-Null; Copy-Item -Force $dir\kube-dc-new.exe $work\new\kube-dc.exe; Copy-Item -Force $dir\wintun.dll $work\new
      # Somebody holds the old file open: that is in nobody's way.
      Set-Content -Encoding ASCII "$work\hold.ps1" "`$f = [IO.File]::Open('$was\kube-dc.exe', 'Open', 'Read', 'Read'); 'held'; Start-Sleep 600"
      Task hold "powershell.exe -NoProfile -ExecutionPolicy Bypass -File $work\hold.ps1"; Within 20 'the old file is held open' { (Get-Content -Raw -ErrorAction SilentlyContinue "$work\hold.txt") -like 'held*' }
      if (Test-Path $dir\kube-dc-broken.exe) {
        # One whose service ends at once.
        New-Item -ItemType Directory -Force $work\broken | Out-Null; Copy-Item -Force $dir\kube-dc-broken.exe $work\broken\kube-dc.exe; Copy-Item -Force $dir\wintun.dll $work\broken
        Refused 'an update that does not start fails' { Quiet $work\broken\kube-dc.exe vpn service install }
        Check 'and the service there was runs again' { (Get-Service $link).Status -eq 'Running' -and (Own) -eq $was -and (Get-CimInstance Win32_Service -Filter "Name='$link'").PathName -like "*$was*" }
        Within 60 'and so does the connection' { (Web 10.0.10.9) -and (State connected) }
      }
      Check 'a newer one installs over it meanwhile' { (Quiet $work\new\kube-dc.exe vpn service install) -and (Get-FileHash "$(Own)\kube-dc.exe").Hash -eq (Get-FileHash $work\new\kube-dc.exe).Hash -and (Get-CimInstance Win32_Service -Filter "Name='$link'").PathName -like "*$(Own)*" }
      Within 40 'and the connection is there again' { (Web 10.0.10.9) -and (State connected) }
      Get-CimInstance Win32_Process -Filter "Name='powershell.exe'" | Where-Object { $_.CommandLine -like '*hold.ps1*' } | ForEach-Object { Stop-Process -Force $_.ProcessId }
    }
    $session = (qwinsta.exe | Select-String "\s$Person\s+(\d+)").Matches[0].Groups[1].Value
    tsdiscon.exe $session; Within 30 'the person leaves the screen: the VPN ends' { Code Forbidden }
    Check 'nothing is left then' { NoTunnel }
    HangUp
    Check 'the service uninstalls' { Quiet $exe vpn service uninstall }
    Check 'without a trace' { -not (Test-Path $base) -and -not (Get-Service -ErrorAction SilentlyContinue $link) -and (NoTunnel) -and -not (Test-Path "HKLM:\SYSTEM\CurrentControlSet\Services\EventLog\Application\$link") }
  }
  'restart' { if (-not (State connected) -or @(Running).Count -eq 0) { HangUp; Connect }; Within 60 'connected' { State connected }; Check 'with name rules' { @(Rules).Count -gt 0 } }
  'restarted' {
    "since the start: $([Math]::Round(((Get-Date) - (Get-CimInstance Win32_OperatingSystem).LastBootUpTime).TotalSeconds)) s"
    Within 60 'the service runs' { (Get-Service $link).Status -eq 'Running' }
    Within 10 'nothing of the VPN is left' { NoTunnel }
    Check 'a public name resolves' { (Resolves www.test.example) -eq '192.0.2.80' }
  }
  default { throw "no such part: $Part" }
}
exit $script:failed
