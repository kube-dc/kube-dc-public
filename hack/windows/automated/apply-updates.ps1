# apply-updates.ps1 -- installs Windows updates in the build VM (bake.sh --updates).
#
# bootstrap.ps1 runs it after a restart, restarts again when it returns 3010 and runs it
# once more, until it returns 0: nothing is left to install. Any other code stops the
# bake, so an image that should be up to date is never sealed with an update missing.
#
# It talks to Windows Update directly. A PowerShell module would be one more download
# to pin, and would stay in the image.
$ErrorActionPreference = 'Stop'
$upgrades = '3689bdc8-b205-4af4-8d4a-a63924c5e9d5'   # the category of a new Windows version
$session = New-Object -ComObject Microsoft.Update.Session
for ($round = 1; $round -le 5; $round++) {
  # What Windows would install by itself: neither optional updates nor drivers.
  $found = $session.CreateUpdateSearcher().Search("IsInstalled=0 and IsHidden=0 and BrowseOnly=0 and Type='Software'").Updates
  $wanted = New-Object -ComObject Microsoft.Update.UpdateColl
  foreach ($update in $found) {
    if (@($update.Categories | ForEach-Object { $_.CategoryID }) -contains $upgrades) {
      Write-Output "updates: leaving out $($update.Title)"
      continue
    }
    if (-not $update.EulaAccepted) { $update.AcceptEula() }
    [void]$wanted.Add($update)
  }
  if (-not $wanted.Count) {
    Write-Output 'updates: nothing left to install'
    # Superseded files and the downloads would only make every clone larger.
    & dism.exe /Online /Quiet /NoRestart /Cleanup-Image /StartComponentCleanup /ResetBase
    if ($LASTEXITCODE -ne 0) { Write-Output "updates: component cleanup exit $LASTEXITCODE" }
    Remove-Item "$env:SystemRoot\SoftwareDistribution\Download\*" -Recurse -Force -ErrorAction SilentlyContinue
    exit 0
  }
  Write-Output "updates: round $round, $($wanted.Count) to install"
  $downloader = $session.CreateUpdateDownloader()
  $downloader.Updates = $wanted
  $downloaded = $downloader.Download().ResultCode   # 2 done, 3 done with errors
  if ($downloaded -notin 2, 3) { Write-Output "updates: download result $downloaded"; exit 1 }
  $installer = $session.CreateUpdateInstaller()
  $installer.Updates = $wanted
  $result = $installer.Install()
  for ($i = 0; $i -lt $wanted.Count; $i++) {
    $each = $result.GetUpdateResult($i)
    Write-Output ("updates: result {0} 0x{1:X8} {2}" -f $each.ResultCode, $each.HResult, $wanted.Item($i).Title)
  }
  if ($result.RebootRequired) { exit 3010 }
}
Write-Output 'updates: some updates still do not install'
exit 1
