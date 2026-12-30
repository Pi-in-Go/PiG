# SPDX-License-Identifier: MIT
# Installs, updates and uninstalls PiG Roam on this Windows machine from releases of its own, the way a person does. It
# changes this user's PATH and Start menu, so it is for a machine nobody uses.
param([string]$web, [string]$old, [string]$new)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false

$dir = Join-Path $env:LOCALAPPDATA 'Programs\PiG Roam'
$cli = Join-Path $dir 'pig-roam-cli.exe'
$app = Join-Path $dir 'pig-roam.exe'
$link = Join-Path ([Environment]::GetFolderPath('Programs')) 'PiG Roam.lnk'
$listed = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.piingo.pigroam'
function Path-Now { [string](Get-Item 'HKCU:\Environment').GetValue('Path', '', 'DoNotExpandEnvironmentNames') }
function Check([bool]$ok, [string]$what) { if (-not $ok) { throw "FAILED: $what" }; Write-Host "ok: $what" }
function Wait-For([scriptblock]$that, [string]$what) {
  for ($i = 0; $i -lt 120 -and -not (& $that); $i++) { Start-Sleep -Milliseconds 500 }
  Check ([bool](& $that)) $what
}
function Offer([string]$version) {
  @(@{ tag_name = 'v9.9.9' }, @{ tag_name = 'apps/pig-roam/v9.9.9'; draft = $true }, @{ tag_name = 'apps/pig-roam/v9.9.9-rc.1' }, @{ tag_name = "apps/pig-roam/v$version" }) |
    ConvertTo-Json | Set-Content "$web/releases.json"
}
function Assert-CleanInstallManifest([string]$InstallDir, [string]$ExpectedVersion) {
  $staleOld = @(Get-ChildItem -Path $InstallDir -Filter '*.old' -Recurse -ErrorAction SilentlyContinue)
  Check ($staleOld.Count -eq 0) "clean install manifest: 0 *.old files remain (found $($staleOld.Count))"

  $appExe = Join-Path $InstallDir 'pig-roam.exe'
  $cliExe = Join-Path $InstallDir 'pig-roam-cli.exe'
  Check (Test-Path $appExe) 'clean install manifest: pig-roam.exe exists'
  Check (Test-Path $cliExe) 'clean install manifest: pig-roam-cli.exe exists'

  $appVersion = [string](Get-Item $appExe).VersionInfo.FileVersion
  $cliVersion = [string](& $cliExe --version)
  Check ($appVersion -like "$ExpectedVersion*") `
    "clean install manifest: pig-roam.exe PE FileVersion ($appVersion) matches $ExpectedVersion"
  Check ($cliVersion -eq "pig-roam $ExpectedVersion") `
    "clean install manifest: pig-roam-cli.exe --version ($cliVersion) matches pig-roam $ExpectedVersion"

  $expectedBin = (Join-Path $InstallDir 'bin').TrimEnd('\')
  $pathEntries = @((Path-Now) -split ';' | Where-Object { $_.Trim().TrimEnd('\') -ieq $expectedBin })
  Check ($pathEntries.Count -eq 1) "clean install manifest: HKCU:\Environment\Path contains $expectedBin exactly once (found $($pathEntries.Count))"
}

$running = $null
$server = Start-Process python -ArgumentList '-m', 'http.server', '8099', '--bind', '127.0.0.1', '--directory', $web -PassThru -WindowStyle Hidden
try {
  $env:PIG_ROAM_DOWNLOAD_BASE = 'http://127.0.0.1:8099'
  $env:PIG_ROAM_RELEASES_URL = 'http://127.0.0.1:8099/releases.json'
  $env:PIG_ROAM_NO_SETUP = '1'
  # A value with a variable in it, which has to stay one.
  Set-ItemProperty 'HKCU:\Environment' Path '%USERPROFILE%\my tools;C:\other' -Type ExpandString
  $before = Path-Now
  Offer $old
  Wait-For { try { (Invoke-WebRequest "$env:PIG_ROAM_DOWNLOAD_BASE/install.ps1").StatusCode -eq 200 } catch { $false } } 'the releases are served'

  powershell -NoProfile -Command "irm $env:PIG_ROAM_DOWNLOAD_BASE/install.ps1 | iex"
  Check ((& $cli --version) -eq "pig-roam $old") "installed $old"
  Check (Test-Path $link) 'it is in the Start menu'
  Check ((Get-ItemProperty $listed).DisplayVersion -eq $old) 'Windows lists it'
  Check ((Path-Now) -eq "$before;$dir\bin") 'its command is on PATH, and the rest of PATH is as it was'
  $env:Path += ";$dir\bin"
  Check ((cmd /c 'pig-roam --version') -eq "pig-roam $old") 'the command runs'

  # A download that differs from its checksum changes nothing.
  $bad = "$web/apps/pig-roam/v0.0.3"
  New-Item -ItemType Directory $bad | Out-Null
  $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
  Copy-Item "$web/apps/pig-roam/v$new/pig-roam-$new-windows-$arch-setup.exe" "$bad/pig-roam-0.0.3-windows-$arch-setup.exe"
  "$('a' * 64)  pig-roam-0.0.3-windows-$arch-setup.exe" | Set-Content "$bad/SHA256SUMS"
  Offer '0.0.3'
  $said = (cmd /c 'pig-roam update 2>&1') -join "`n"
  Check ($LASTEXITCODE -eq 1 -and $said -match 'pig-roam update: checksum mismatch') "a wrong download is refused: $said"
  Check ((& $cli --version) -eq "pig-roam $old") 'and the copy stays'

  $running = Start-Process $app -PassThru
  Start-Sleep 5
  Check (-not $running.HasExited) 'the app runs'
  # Inject simulated stale *.old artifacts to verify upgrade + startup converges a dirty directory.
  'stale-app-artifact' | Set-Content (Join-Path $dir 'pig-roam.exe.stale.old')
  'stale-cli-artifact' | Set-Content (Join-Path $dir 'pig-roam-cli.exe.stale.old')
  Check ((@(Get-ChildItem -Path $dir -Filter '*.old')).Count -ge 2) 'simulated stale *.old files injected before upgrade'
  Offer $new
  cmd /c 'pig-roam update'
  Check ($LASTEXITCODE -eq 0) 'the update ends well while the app and the command run'
  Check ((& $cli --version) -eq "pig-roam $new") "updated to $new"
  Check (-not $running.HasExited) 'the app that ran still runs'
  Check ((Path-Now) -eq "$before;$dir\bin") 'PATH has the command once'
  Check ((Get-ItemProperty $listed).DisplayVersion -eq $new) 'Windows lists the new version'
  Check ((cmd /c 'pig-roam update') -match 'is the newest version') 'there is nothing more to update to'
  Stop-Process $running
  $running.WaitForExit()
  $running = Start-Process $app -PassThru
  Wait-For { -not (Get-ChildItem $dir -Filter *.old) } 'the new app starts and clears what the update left'
  Check (-not $running.HasExited) 'the new app runs'
  Stop-Process $running
  $running.WaitForExit()
  Assert-CleanInstallManifest $dir $new

  Start-Process (Join-Path $dir 'Uninstall.exe') '/S'
  Wait-For { -not (Test-Path $dir) } 'uninstalling removes it'
  Wait-For { -not (Test-Path $listed) } 'Windows lists it no more'
  Check (-not (Test-Path $link)) 'the Start menu has it no more'
  Check ((Path-Now) -eq $before) 'PATH is as it was'
} finally {
  if ($running -and -not $running.HasExited) { Stop-Process $running -Force -ErrorAction SilentlyContinue }
  Stop-Process $server -ErrorAction SilentlyContinue
}
