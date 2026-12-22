; SPDX-License-Identifier: MIT
; makensis /NOCD runs from the extracted source root after payload signing.
Unicode true
Name "PiG Roam ${VERSION}"
OutFile "installer\PiGRoamSetup.exe"
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Programs\PiG Roam"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.piingo.pigroam"

Page instfiles
UninstPage uninstConfirm
UninstPage instfiles

Section "PiG Roam"
  SetOutPath "$INSTDIR"
  File "stage\pig-roam.exe"
  File "stage\pig-roam-cli.exe"
  File "stage\LICENSE"
  File "stage\NOTICE"
  File "stage\THIRD_PARTY_NOTICES.md"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\PiG Roam.lnk" "$INSTDIR\pig-roam.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "PiG Roam"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  Delete "$SMPROGRAMS\PiG Roam.lnk"
  Delete "$INSTDIR\pig-roam.exe"
  Delete "$INSTDIR\pig-roam-cli.exe"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\NOTICE"
  Delete "$INSTDIR\THIRD_PARTY_NOTICES.md"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd
