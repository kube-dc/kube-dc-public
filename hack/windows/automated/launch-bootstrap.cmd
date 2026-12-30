@echo off
REM launch-bootstrap.cmd — the OUTER launcher, and the only thing in the bake that is
REM guaranteed to leave a trace.
REM
REM WHY THIS EXISTS. Three bakes produced Windows fully installed with NO C:\bootstrap.log
REM and NO C:\BUILD_FAILED, and I read that as "bootstrap.ps1 never ran". That inference
REM was never sound, and codex identified the two reasons:
REM
REM   1. The old launcher was:
REM        for %d in (D E F G H I) do if exist %d:\bootstrap.ps1 powershell -File %d:\bootstrap.ps1
REM      which SILENTLY SUCCEEDS when nothing matches. Missing media, or a drive letter
REM      outside D-I, is indistinguishable from a script that ran and died.
REM   2. bootstrap.ps1's own first Log call is inside its try block, and its Die handler
REM      calls that same Log before writing BUILD_FAILED. If C:\bootstrap.log cannot be
REM      created, NEITHER file appears even though PowerShell ran fine.
REM
REM And the leading theory for the v8 regression is AMSI: Windows PowerShell 5.1 submits
REM the whole script buffer to Defender before executing a single line, and the v8 block
REM added cmd.exe invocation, service manipulation and a write to
REM C:\Windows\Setup\Scripts\SetupComplete.cmd — persistence-shaped content. A rejection
REM there also produces no log. Note -ExecutionPolicy Bypass does NOT bypass AMSI.
REM
REM So this logs to C:\bootstrap-launch.log using pure CMD redirection, before PowerShell
REM is involved at all, and records the drive scan, the copy, the exit code and any
REM PowerShell output. Whatever fails next time, it says so.
set LAUNCHLOG=C:\bootstrap-launch.log
echo [%DATE% %TIME%] launcher start > "%LAUNCHLOG%" 2>&1

set FOUND=
for %%d in (D E F G H I J K L M N O P Q R S T U V W X Y Z) do (
  if exist %%d:\bootstrap.ps1 (
    if not defined FOUND set FOUND=%%d
    echo [%DATE% %TIME%] found bootstrap.ps1 on %%d: >> "%LAUNCHLOG%" 2>&1
  )
)

if not defined FOUND (
  echo [%DATE% %TIME%] BOOTSTRAP_NOT_FOUND on any drive D-Z >> "%LAUNCHLOG%" 2>&1
  wmic logicaldisk get deviceid,volumename,description >> "%LAUNCHLOG%" 2>&1
  echo BOOTSTRAP_NOT_FOUND > C:\BUILD_FAILED
  exit /b 1
)

REM Copy locally first: running from the CDROM means a media read error mid-parse looks
REM like a script bug, and the copy also proves the media is readable end to end.
copy /Y %FOUND%:\bootstrap.ps1 C:\kube-dc-bootstrap.ps1 >> "%LAUNCHLOG%" 2>&1
if errorlevel 1 (
  echo [%DATE% %TIME%] COPY_FAILED from %FOUND%: >> "%LAUNCHLOG%" 2>&1
  echo COPY_FAILED > C:\BUILD_FAILED
  exit /b 1
)
for %%A in (C:\kube-dc-bootstrap.ps1) do echo [%DATE% %TIME%] local copy is %%~zA bytes >> "%LAUNCHLOG%" 2>&1
certutil -hashfile C:\kube-dc-bootstrap.ps1 SHA256 >> "%LAUNCHLOG%" 2>&1

echo [%DATE% %TIME%] invoking powershell >> "%LAUNCHLOG%" 2>&1
powershell -ExecutionPolicy Bypass -NoProfile -File C:\kube-dc-bootstrap.ps1 >> "%LAUNCHLOG%" 2>&1
echo [%DATE% %TIME%] powershell exited with %ERRORLEVEL% >> "%LAUNCHLOG%" 2>&1
exit /b %ERRORLEVEL%
