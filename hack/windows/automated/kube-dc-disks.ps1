# kube-dc-disks.ps1 -- keep the guest's disks in step with what the platform attached.
#
# Runs as SYSTEM from the "kube-dc disks" scheduled task: at startup and every
# minute. Each run is idempotent and cheap when nothing changed.
#
#  1. Disks the platform attached come online. Windows Server leaves new disks on a
#     shared bus (virtio-SCSI, used for every disk attached to a running VM) offline.
#  2. A RAW disk is initialized (GPT) and formatted NTFS only when it is provably
#     blank: its first and last MiB are all zeros, as on a new blank volume. A RAW
#     disk that holds anything else (a Linux file system, an LVM member) is left
#     alone, because formatting it would destroy data Windows cannot read.
#  3. A volume whose disk grew (the root disk on a larger clone, or a disk expanded
#     in the console) is extended into the free space that follows it.
#
# Disks under 1 GiB are skipped: those are the cloud-init and config drives.
# Log: C:\ProgramData\kube-dc\disks.log

$ErrorActionPreference = 'Continue'
$dir = 'C:\ProgramData\kube-dc'
New-Item -ItemType Directory -Force -Path $dir | Out-Null
$log = Join-Path $dir 'disks.log'
function Note($m) { Add-Content -Path $log -Value ('{0:u} {1}' -f (Get-Date), $m) }

function Test-Blank($disk) {
  $path = '\\.\PhysicalDrive' + $disk.Number
  $len = 1MB
  $buf = New-Object byte[] $len
  $fs = [System.IO.File]::Open($path, 'Open', 'Read', 'ReadWrite')
  try {
    foreach ($offset in @(0, ([int64]$disk.Size - $len))) {
      $fs.Position = $offset
      $read = 0
      while ($read -lt $len) {
        $n = $fs.Read($buf, $read, $len - $read)
        if ($n -le 0) { return $false }
        $read += $n
      }
      if (@($buf -ne 0).Count -ne 0) { return $false }
    }
    return $true
  } finally { $fs.Dispose() }
}

# A rescan takes seconds, so do it only at boot and every fifth minute. A newly
# attached disk does not need it (Plug and Play announces it); a disk that grew
# while the VM ran is picked up by the next rescan.
$uptime = (Get-Date) - (Get-CimInstance Win32_OperatingSystem).LastBootUpTime
if ($uptime.TotalMinutes -lt 5 -or (Get-Date).Minute % 5 -eq 0) {
  Update-HostStorageCache -ErrorAction SilentlyContinue
}

foreach ($disk in @(Get-Disk | Where-Object { $_.Size -ge 1GB })) {
  $n = $disk.Number
  try {
    if ($disk.IsOffline) {
      Set-Disk -Number $n -IsOffline $false
      Note "disk $n ($([math]::Round($disk.Size / 1GB)) GB) brought online"
    }
    if ($disk.IsReadOnly) { Set-Disk -Number $n -IsReadOnly $false }
    $disk = Get-Disk -Number $n

    if ($disk.PartitionStyle -eq 'RAW') {
      $marker = Join-Path $dir ('not-blank-' + ($disk.UniqueId -replace '[^A-Za-z0-9]', ''))
      if (Test-Path $marker) { continue }
      if (-not (Test-Blank $disk)) {
        Set-Content -Path $marker -Value (Get-Date -Format u)
        Note "disk $n is RAW but not blank -- left unformatted"
        continue
      }
      Initialize-Disk -Number $n -PartitionStyle GPT
      $vol = New-Partition -DiskNumber $n -UseMaximumSize -AssignDriveLetter |
        Format-Volume -FileSystem NTFS -NewFileSystemLabel 'data' -Confirm:$false
      Note "disk $n was blank: formatted NTFS as $($vol.DriveLetter):"
      continue
    }

    # Extend the last lettered (or mounted) partition into free space after it.
    # The size query is slow, so ask only when the disk has unallocated space, and
    # remember a disk whose free space cannot be used (for example, it lies behind
    # a recovery partition) until the disk changes size again.
    if ($disk.LargestFreeExtent -lt 1GB) { continue }
    $stuck = Join-Path $dir ('no-extend-' + ($disk.UniqueId -replace '[^A-Za-z0-9]', '') + '-' + $disk.Size)
    if (Test-Path $stuck) { continue }
    $part = Get-Partition -DiskNumber $n -ErrorAction SilentlyContinue |
      Where-Object { $_.DriveLetter -or ($_.AccessPaths | Where-Object { $_ -notlike '\\?\Volume*' }) } |
      Sort-Object Offset | Select-Object -Last 1
    if (-not $part) { continue }
    $max = (Get-PartitionSupportedSize -DiskNumber $n -PartitionNumber $part.PartitionNumber).SizeMax
    if ($max - $part.Size -ge 1GB) {
      Resize-Partition -DiskNumber $n -PartitionNumber $part.PartitionNumber -Size $max
      Note ("disk {0} partition {1} extended to {2} GB" -f $n, $part.PartitionNumber, [math]::Round($max / 1GB, 1))
    } else {
      Set-Content -Path $stuck -Value (Get-Date -Format u)
      Note "disk $n has free space the last volume cannot use -- not extended"
    }
  } catch {
    Note "disk ${n}: $_"
  }
}
