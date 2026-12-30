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

; Windows keeps the file of a program that runs, but lets it be renamed: back up both binaries before writing either
; so a partial failure restores both files atomically, and delete the old ones only after both writes succeed.
!macro BackupBinary name outVar
  StrCpy ${outVar} ""
  ${If} ${FileExists} "$INSTDIR\${name}"
    GetTempFileName $0 "$INSTDIR"
    Delete "$0"
    ; Windows Defender / SmartScreen can briefly hold a newly-written or freshly-started
    ; executable without FILE_SHARE_DELETE. Retry up to 10 times (2.5s) before failing.
    StrCpy $3 0
    ${Do}
      ClearErrors
      Rename "$INSTDIR\${name}" "$0.${name}.old"
      ${IfNot} ${Errors}
        ${ExitDo}
      ${EndIf}
      IntOp $3 $3 + 1
      ${If} $3 >= 10
        ${If} $1 != ""
          Delete "$INSTDIR\pig-roam-cli.exe"
          Rename "$1" "$INSTDIR\pig-roam-cli.exe"
        ${EndIf}
        SetErrorLevel 3
        Abort "Could not back up ${name}"
      ${EndIf}
      Sleep 250
    ${Loop}
    StrCpy ${outVar} "$0.${name}.old"
  ${EndIf}
!macroend

!macro RestoreBinary name bakVar
  Delete "$INSTDIR\${name}"
  ${If} ${bakVar} != ""
    Rename "${bakVar}" "$INSTDIR\${name}"
  ${EndIf}
!macroend

Section "PiG Roam"
  SetOutPath "$INSTDIR"
  SetOverwrite try
  Delete "$INSTDIR\*.old"
  StrCpy $1 ""
  StrCpy $2 ""
  !insertmacro BackupBinary "pig-roam-cli.exe" $1
  !insertmacro BackupBinary "pig-roam.exe" $2
  ClearErrors
  File "stage\pig-roam-cli.exe"
  ${If} ${Errors}
    !insertmacro RestoreBinary "pig-roam-cli.exe" $1
    !insertmacro RestoreBinary "pig-roam.exe" $2
    SetErrorLevel 3
    Abort "Could not write pig-roam-cli.exe"
  ${EndIf}
  ClearErrors
  File "stage\pig-roam.exe"
  ${If} ${Errors}
    !insertmacro RestoreBinary "pig-roam-cli.exe" $1
    !insertmacro RestoreBinary "pig-roam.exe" $2
    SetErrorLevel 3
    Abort "Could not write pig-roam.exe"
  ${EndIf}
  ${If} $1 != ""
    Delete "$1"
  ${EndIf}
  ${If} $2 != ""
    Delete "$2"
  ${EndIf}
  File "stage\LICENSE"
  File "stage\NOTICE"
  File "stage\THIRD_PARTY_NOTICES.md"
  SetOutPath "$INSTDIR\bin"
  File "automation\release\pig-roam.cmd"
  InitPluginsDir
  File "/oname=$PLUGINSDIR\path.ps1" "automation\release\path.ps1"
  SetOutPath "$INSTDIR"
  ExecShellWait "" "$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" '-NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\path.ps1" add "$INSTDIR\bin"' SW_HIDE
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
  ExecShellWait "" "$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" '-NoProfile -ExecutionPolicy Bypass -File "$PLUGINSDIR\path.ps1" remove "$INSTDIR\bin"' SW_HIDE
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
