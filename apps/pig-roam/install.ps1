# SPDX-License-Identifier: MIT
#
# PiG Roam installer for Windows.
#
#   irm https://raw.githubusercontent.com/Pi-in-Go/PiG/main/apps/pig-roam/install.ps1 | iex
#
# Downloads the setup program of the PiG Roam release for this machine from GitHub Releases, checks it against the
# release's SHA256SUMS, and runs it for this user, without administrator rights. It stops before it changes anything when
# there is no release, no checksum, or a checksum that differs. `pig-roam update` runs it too, with PIG_ROAM_UPDATE=1.
#
# Then `pig-roam setup` fetches Node.js and the pig agent, each only when this machine has none.
#
# Environment: PIG_ROAM_VERSION, PIG_ROAM_INSTALL_DIR (default: %LOCALAPPDATA%\Programs\PiG Roam), PIG_ROAM_NO_SETUP,
# PIG_ROAM_RELEASES_URL and PIG_ROAM_DOWNLOAD_BASE, as in install.sh.

function Install-PiGRoam {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

  $releases = if ($env:PIG_ROAM_RELEASES_URL) { $env:PIG_ROAM_RELEASES_URL } else { 'https://api.github.com/repos/Pi-in-Go/PiG/releases?per_page=100' }
  $base = if ($env:PIG_ROAM_DOWNLOAD_BASE) { $env:PIG_ROAM_DOWNLOAD_BASE.TrimEnd('/') } else { 'https://github.com/Pi-in-Go/PiG/releases/download' }
  $dir = if ($env:PIG_ROAM_INSTALL_DIR) { $env:PIG_ROAM_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\PiG Roam' }
  $dir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($dir)
  if ($dir.Length -gt 3) { $dir = $dir.TrimEnd('\', '/') }

  # A 32-bit PowerShell names the machine's own architecture in the second variable.
  $machine = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
  $arch = switch ($machine) { 'AMD64' { 'amd64' } 'ARM64' { 'arm64' } default { throw "unsupported CPU architecture $machine" } }

  $version = $env:PIG_ROAM_VERSION
  if (-not $version) {
    # The repository also holds PiG's own releases. A pre-release is chosen only when there is no other.
    $all = @((Invoke-RestMethod -UseBasicParsing -Uri $releases) | ForEach-Object { $_ } |
      Where-Object { -not $_.draft -and $_.tag_name -like 'apps/pig-roam/v*' } | ForEach-Object { $_.tag_name.Substring(15) })
    $version = @($all | Where-Object { $_ -notlike '*-*' }) + $all | Select-Object -First 1
    if (-not $version) { throw 'no PiG Roam release is published yet' }
  }
  $version = $version -replace '^v', ''
  if ($version -cnotmatch '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$') { throw "not a release version: $version" }

  $name = "pig-roam-$version-windows-$arch-setup.exe"
  $url = "$base/apps/pig-roam/v$version"
  $work = Join-Path ([IO.Path]::GetTempPath()) ('pig-roam-install-' + [Guid]::NewGuid().ToString('N'))
  $backup = Join-Path $work 'backup'
  [void](New-Item -ItemType Directory -Path $work)
  [void](New-Item -ItemType Directory -Path $backup)
  $restoreBackups = {
    foreach ($binName in @('pig-roam-cli.exe', 'pig-roam.exe')) {
      $bak = Join-Path $backup $binName
      if (Test-Path -LiteralPath $bak -PathType Leaf) {
        $dst = Join-Path $dir $binName
        if (Test-Path -LiteralPath $dst -PathType Leaf) {
          $stale = "$dst.failed.$([Guid]::NewGuid().ToString('N'))"
          try {
            Move-Item -LiteralPath $dst -Destination $stale -Force
            Copy-Item -LiteralPath $bak -Destination $dst -Force
            Remove-Item -LiteralPath $stale -Force -ErrorAction SilentlyContinue
          } catch {
            Copy-Item -LiteralPath $bak -Destination $dst -Force
          }
        } else {
          Copy-Item -LiteralPath $bak -Destination $dst -Force
        }
      }
    }
  }
  $program = Join-Path $dir 'pig-roam-cli.exe'
  $says = $null
  try {
    Write-Host "pig-roam-install: Downloading PiG Roam $version for windows-$arch"
    $sums = Join-Path $work 'SHA256SUMS'
    $setup = Join-Path $work $name
    try { Invoke-WebRequest -UseBasicParsing -Uri "$url/SHA256SUMS" -OutFile $sums }
    catch { throw "PiG Roam $version has no SHA256SUMS at ${url}; refusing to install what cannot be checked" }
    try { Invoke-WebRequest -UseBasicParsing -Uri "$url/$name" -OutFile $setup }
    catch { throw "could not download $url/$name" }
    $entry = @(Get-Content $sums | Where-Object { $_ -match ('^[0-9a-fA-F]{64} [ *]' + [regex]::Escape($name) + '$') })
    if ($entry.Count -ne 1) { throw "SHA256SUMS has no single valid entry for $name" }
    $expected = $entry[0].Substring(0, 64).ToLowerInvariant()
    $actual = (Get-FileHash -Algorithm SHA256 $setup).Hash.ToLowerInvariant()
    if ($actual -ne $expected) { throw "checksum mismatch for ${name}: expected $expected, got $actual" }
    Write-Host "pig-roam-install: Verified SHA-256 $actual"

    foreach ($binName in @('pig-roam-cli.exe', 'pig-roam.exe')) {
      $existing = Join-Path $dir $binName
      if (Test-Path -LiteralPath $existing -PathType Leaf) {
        Copy-Item -LiteralPath $existing -Destination (Join-Path $backup $binName) -Force
      }
    }

    # /D is the setup program's last argument and takes the rest of the line, unquoted.
    $run = Start-Process -FilePath $setup -ArgumentList "/S /D=$dir" -Wait -PassThru
    if ($run.ExitCode -ne 0) {
      & $restoreBackups
      throw "the setup program could not write to $dir (exit code $($run.ExitCode))"
    }
    try {
      $says = & $program --version
    } catch {
      & $restoreBackups
      throw 'the downloaded PiG Roam does not run on this machine'
    }
    if ($LASTEXITCODE -ne 0 -or $says -ne "pig-roam $version") {
      & $restoreBackups
      throw 'the downloaded PiG Roam does not run on this machine'
    }
  } finally {
    Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
  }
  if ($env:PIG_ROAM_UPDATE -eq '1') {
    Write-Host "pig-roam-install: Updated to PiG Roam $version"
    return
  }
  Write-Host "pig-roam-install: Installed $says to $dir"
  $env:Path = "$env:Path;$(Join-Path $dir 'bin')"
  if ($env:PIG_ROAM_NO_SETUP -ne '1') {
    & $program setup
    if ($LASTEXITCODE -ne 0) { Write-Host 'pig-roam-install: PiG Roam is installed, but its setup did not finish. Run `pig-roam setup` to try again' }
  }
  Write-Host 'pig-roam-install: Open PiG Roam from the Start menu, or run: pig-roam'
}

try { Install-PiGRoam }
catch {
  [Console]::Error.WriteLine("pig-roam-install: error: $($_.Exception.Message)")
  # Run by `iex`, an exit would close the person's window.
  if ($PSCommandPath) { exit 1 }
}
