!include "LogicLib.nsh"

!ifndef VERSION
  !define VERSION "0.9.0-rc44"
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

Page directory
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles

Section "Install"
  ; Gracefully ask only processes running from $INSTDIR to close before forced cleanup.
  nsExec::ExecToLog 'powershell -NoProfile -Command "$$p=[IO.Path]::GetFullPath(\"$INSTDIR\").TrimEnd(\"\\\"); Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -and $$_.ExecutablePath.StartsWith($$p, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { Stop-Process -Id $$_.ProcessId -ErrorAction SilentlyContinue }"'
  Sleep 2000
  nsExec::ExecToLog 'powershell -NoProfile -Command "$$p=[IO.Path]::GetFullPath(\"$INSTDIR\").TrimEnd(\"\\\"); Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -and $$_.ExecutablePath.StartsWith($$p, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { Stop-Process -Id $$_.ProcessId -Force -ErrorAction SilentlyContinue }"'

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
  nsExec::ExecToLog 'powershell -NoProfile -Command "$$p=[IO.Path]::GetFullPath(\"$INSTDIR\").TrimEnd(\"\\\"); Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -and $$_.ExecutablePath.StartsWith($$p, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { Stop-Process -Id $$_.ProcessId -ErrorAction SilentlyContinue }"'
  Sleep 2000
  nsExec::ExecToLog 'powershell -NoProfile -Command "$$p=[IO.Path]::GetFullPath(\"$INSTDIR\").TrimEnd(\"\\\"); Get-CimInstance Win32_Process | Where-Object { $$_.ExecutablePath -and $$_.ExecutablePath.StartsWith($$p, [StringComparison]::OrdinalIgnoreCase) } | ForEach-Object { Stop-Process -Id $$_.ProcessId -Force -ErrorAction SilentlyContinue }"'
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
