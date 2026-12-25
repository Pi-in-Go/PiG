; SPDX-License-Identifier: MIT
; makensis /NOCD runs from the extracted source root after payload signing.
Unicode true
!include LogicLib.nsh
!include WinMessages.nsh
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.piingo.pigroam"
Name "PiG Roam ${VERSION}"
OutFile "installer\PiGRoamSetup.exe"
Icon "automation\release\setup.ico"
UninstallIcon "automation\release\setup.ico"
ManifestDPIAware true
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Programs\PiG Roam"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
AutoCloseWindow true

Page instfiles
UninstPage uninstConfirm
UninstPage instfiles

; Windows keeps the file of a program that runs, but lets it be renamed: the new one takes its place, and the old one goes
; when it no longer runs.
!macro Replace name
  GetTempFileName $0 "$INSTDIR"
  Delete "$0"
  Rename "$INSTDIR\${name}" "$0.old"
  ClearErrors
  File "stage\${name}"
  ${If} ${Errors}
    Delete "$INSTDIR\${name}"
    Rename "$0.old" "$INSTDIR\${name}"
    SetErrorLevel 3
    Abort "Could not write ${name}"
  ${EndIf}
  Delete "$0.old"
!macroend

Section "PiG Roam"
  SetOutPath "$INSTDIR"
  SetOverwrite try
  Delete "$INSTDIR\*.old"
  !insertmacro Replace "pig-roam-cli.exe"
  !insertmacro Replace "pig-roam.exe"
  File "stage\LICENSE"
  File "stage\NOTICE"
  File "stage\THIRD_PARTY_NOTICES.md"
  SetOutPath "$INSTDIR\bin"
  File "automation\release\pig-roam.cmd"
  InitPluginsDir
  File "/oname=$PLUGINSDIR\path.ps1" "automation\release\path.ps1"
  SetOutPath "$INSTDIR"
  ExecShellWait "" "powershell.exe" '-NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\path.ps1" add "$INSTDIR\bin"' SW_HIDE
  SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=2000
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\PiG Roam.lnk" "$INSTDIR\pig-roam.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "PiG Roam"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\pig-roam.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Function .onInstSuccess
  ${IfNot} ${Silent}
    Exec '"$INSTDIR\pig-roam.exe"'
  ${EndIf}
FunctionEnd

Section "Uninstall"
  InitPluginsDir
  File "/oname=$PLUGINSDIR\path.ps1" "automation\release\path.ps1"
  ExecShellWait "" "powershell.exe" '-NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\path.ps1" remove "$INSTDIR\bin"' SW_HIDE
  SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=2000
  Delete "$SMPROGRAMS\PiG Roam.lnk"
  Delete "$INSTDIR\pig-roam.exe"
  Delete "$INSTDIR\pig-roam-cli.exe"
  Delete "$INSTDIR\*.old"
  Delete "$INSTDIR\bin\pig-roam.cmd"
  RMDir "$INSTDIR\bin"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\NOTICE"
  Delete "$INSTDIR\THIRD_PARTY_NOTICES.md"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd
