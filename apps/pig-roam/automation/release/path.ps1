# SPDX-License-Identifier: MIT
# Adds a folder to this user's PATH, or removes it. It keeps %variables% in the value, and uses no cmdlet: a PowerShell 7
# that is an ancestor of this process can make Windows PowerShell miss its modules.
param([string]$do, [string]$folder)
$key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
$path = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
$kept = [string[]]@()
$has = $false
foreach ($entry in $path.Split(';')) {
  if ($entry -eq $folder) { $has = $true } elseif ($entry -ne '') { $kept += $entry }
}
if ($do -eq 'add' -and -not $has) { $kept += $folder } elseif ($do -ne 'remove' -or -not $has) { exit 0 }
$key.SetValue('Path', [string]::Join(';', $kept), [Microsoft.Win32.RegistryValueKind]::ExpandString)
