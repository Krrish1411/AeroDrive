!include "LogicLib.nsh"

!ifndef VERSION
  !define VERSION "0.9.0-rc45"
!endif
!ifndef VIPRODUCTVERSION
  !define VIPRODUCTVERSION "0.9.0.0"
!endif

!define APP_NAME "AeroDrive"
!define COMPANY "AeroDrive Contributors"
!define EXEC_NAME "aerodrive-desktop.exe"
!define SERVER_NAME "aerodrive-server.exe"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}"

Name "${APP_NAME} ${VERSION}"
OutFile "..\..\dist-release\AeroDrive-${VERSION}-windows-amd64-setup.exe"
InstallDir "$PROGRAMFILES64\${APP_NAME}"
InstallDirRegKey HKLM "${UNINST_KEY}" "InstallLocation"
RequestExecutionLevel admin
SetCompressor /SOLID lzma

VIProductVersion "${VIPRODUCTVERSION}"
VIAddVersionKey "ProductName" "${APP_NAME}"
VIAddVersionKey "CompanyName" "${COMPANY}"
VIAddVersionKey "FileDescription" "${APP_NAME} Setup Installer"
VIAddVersionKey "FileVersion" "${VIPRODUCTVERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"

Page directory
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles

!macro StopAeroDriveProcesses
  ; Pass $INSTDIR via environment variable to avoid PowerShell string interpolation/injection,
  ; and append a trailing backslash so sibling folders (e.g. Aero vs AeroDrive) never match.
  System::Call 'kernel32::SetEnvironmentVariableW(w "AERO_INSTDIR", w "$INSTDIR")'
  nsExec::ExecToLog 'powershell -NoProfile -Command "$$p=[IO.Path]::GetFullPath($$env:AERO_INSTDIR).TrimEnd([char]92)+[char]92; Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -and $$_.ExecutablePath.StartsWith($$p, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { Stop-Process -Id $$_.ProcessId -ErrorAction SilentlyContinue }"'
  ReadRegStr $R0 HKLM "${UNINST_KEY}" "InstallLocation"
  ${If} $R0 != ""
  ${AndIf} $R0 != "$INSTDIR"
    System::Call 'kernel32::SetEnvironmentVariableW(w "AERO_PREV_INSTDIR", w "$R0")'
    nsExec::ExecToLog 'powershell -NoProfile -Command "$$p=[IO.Path]::GetFullPath($$env:AERO_PREV_INSTDIR).TrimEnd([char]92)+[char]92; Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -and $$_.ExecutablePath.StartsWith($$p, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { Stop-Process -Id $$_.ProcessId -ErrorAction SilentlyContinue }"'
  ${EndIf}
  Sleep 2000
  nsExec::ExecToLog 'powershell -NoProfile -Command "$$p=[IO.Path]::GetFullPath($$env:AERO_INSTDIR).TrimEnd([char]92)+[char]92; Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -and $$_.ExecutablePath.StartsWith($$p, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { Stop-Process -Id $$_.ProcessId -Force -ErrorAction SilentlyContinue }"'
  ${If} $R0 != ""
  ${AndIf} $R0 != "$INSTDIR"
    nsExec::ExecToLog 'powershell -NoProfile -Command "$$p=[IO.Path]::GetFullPath($$env:AERO_PREV_INSTDIR).TrimEnd([char]92)+[char]92; Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -and $$_.ExecutablePath.StartsWith($$p, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { Stop-Process -Id $$_.ProcessId -Force -ErrorAction SilentlyContinue }"'
  ${EndIf}
!macroend

Section "Install"
  SetShellVarContext all
  !insertmacro StopAeroDriveProcesses

  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 == ""
    ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $0 == ""
    MessageBox MB_YESNO|MB_ICONINFORMATION "Microsoft Edge WebView2 Runtime was not detected. Open the official Microsoft download page now?" IDNO +2
      ExecShell "open" "https://developer.microsoft.com/en-us/microsoft-edge/webview2/"
  ${EndIf}

  SetOutPath "$INSTDIR"
  File "..\..\win-pkg\${EXEC_NAME}"
  File "..\..\win-pkg\${SERVER_NAME}"

  WriteUninstaller "$INSTDIR\Uninstall.exe"

  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortCut "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk" "$INSTDIR\${EXEC_NAME}"
  CreateShortCut "$SMPROGRAMS\${APP_NAME}\Uninstall ${APP_NAME}.lnk" "$INSTDIR\Uninstall.exe"
  CreateShortCut "$DESKTOP\${APP_NAME}.lnk" "$INSTDIR\${EXEC_NAME}"

  WriteRegStr HKLM "${UNINST_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINST_KEY}" "Publisher" "${COMPANY}"
  WriteRegStr HKLM "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${EXEC_NAME}"
  WriteRegStr HKLM "${UNINST_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  SetShellVarContext all
  !insertmacro StopAeroDriveProcesses
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "AeroDrive"
  ; Remove stale AeroDrive autostart values across loaded user hives when elevated.
  nsExec::ExecToLog 'powershell -NoProfile -Command "Get-ChildItem Registry::HKEY_USERS -ErrorAction SilentlyContinue | ForEach-Object { $$k=\"Registry::$$($$_.Name)\\Software\\Microsoft\\Windows\\CurrentVersion\\Run\"; Remove-ItemProperty -Path $$k -Name AeroDrive -ErrorAction SilentlyContinue }"'

  Delete "$DESKTOP\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\Uninstall ${APP_NAME}.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"

  Delete "$INSTDIR\${EXEC_NAME}"
  Delete "$INSTDIR\${SERVER_NAME}"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  DeleteRegKey HKLM "${UNINST_KEY}"
SectionEnd
