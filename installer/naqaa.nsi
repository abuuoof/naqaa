Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
Name "نقاء"
OutFile "${OUT}"
InstallDir "$PROGRAMFILES64\Naqaa"
RequestExecutionLevel admin
SetCompressor /SOLID lzma
BrandingText " "
!define UNKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Naqaa"
!define MUI_ICON "..\assets\app.ico"
!define MUI_UNICON "..\assets\app.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "side.bmp"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "side.bmp"
!define MUI_WELCOMEPAGE_TITLE "تثبيت نقاء"
!define MUI_WELCOMEPAGE_TEXT "نقاء يحجب الإعلانات والتتبع في كل برامج جهازك.$\r$\n$\r$\nأثناء التثبيت يتغيّر خادم DNS في شبكتك ليمر على نقاء. إذا حذفت البرنامج ترجع إعداداتك الأصلية لحالها.$\r$\n$\r$\nاضغط «تثبيت» للبدء."
!define MUI_FINISHPAGE_TITLE "جهازك صار محميًا"
!define MUI_FINISHPAGE_TEXT "نقاء يشتغل الآن في الخلفية، ومع كل تشغيل للجهاز."
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "افتح نقاء"
!define MUI_FINISHPAGE_RUN_FUNCTION OpenApp
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Arabic"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Naqaa"
VIAddVersionKey "FileDescription" "Naqaa ad blocker setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "GPL-3.0"

Function .onInit
  ${IfNot} ${RunningX64}
  ${OrIfNot} ${AtLeastWin10}
    MessageBox MB_ICONSTOP "نقاء يحتاج ويندوز 10 أو 11 بنواة 64-bit." /SD IDOK
    Abort
  ${EndIf}
  SetRegView 64
FunctionEnd
Function un.onInit
  SetRegView 64
FunctionEnd

; Explorer starts it as the normal user, not as administrator.
Function OpenApp
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\Naqaa.exe"'
FunctionEnd

; Closes our own window and tray icon only.
!macro CloseApp
  nsExec::Exec '"$SYSDIR\taskkill.exe" /F /IM Naqaa.exe /FI "SESSION ne 0"'
  Pop $0
!macroend

; Whatever stopped the setup, the service that was here before comes back.
Function .onInstFailed
  ${If} ${FileExists} "$INSTDIR\Naqaa.exe"
    nsExec::Exec '"$INSTDIR\Naqaa.exe" --install-service'
    Pop $0
  ${EndIf}
FunctionEnd

Section
  SetShellVarContext all
  ${If} ${FileExists} "$INSTDIR\Naqaa.exe"
    nsExec::Exec '"$INSTDIR\Naqaa.exe" --stop-service'
    Pop $0
    ; Windows lets go of the program file a moment after its last process ends.
    ; Copying too early would fail the whole setup.
    ${For} $1 1 40
      !insertmacro CloseApp
      ClearErrors
      FileOpen $2 "$INSTDIR\Naqaa.exe" a
      ${IfNot} ${Errors}
        FileClose $2
        ${Break}
      ${EndIf}
      Sleep 500
    ${Next}
    ClearErrors
  ${EndIf}
  SetOutPath "$INSTDIR"
  File "/oname=Naqaa.exe" "${EXE}"
  File "LICENSE.txt"
  File "${WG}\bin\amd64\wireguard.dll"
  File "/oname=wireguard-LICENSE.txt" "${WG}\LICENSE.txt"
  SetOutPath "$INSTDIR\tor"
  File "${TOR}\tor\tor.exe"
  File "${TOR}\data\geoip"
  File "${TOR}\data\geoip6"
  File "/oname=LICENSE.txt" "${TOR}\docs\tor.txt"
  SetOutPath "$INSTDIR"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  DetailPrint "تشغيل خدمة الحجب"
  nsExec::Exec '"$INSTDIR\Naqaa.exe" --install-service'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_ICONEXCLAMATION "انتسخ البرنامج، لكن الخدمة ما اشتغلت. أعد تشغيل الجهاز ثم افتح نقاء. ما تغيّر شي في إعدادات الشبكة." /SD IDOK
  ${EndIf}
  CreateShortcut "$SMPROGRAMS\نقاء.lnk" "$INSTDIR\Naqaa.exe"
  CreateShortcut "$DESKTOP\نقاء.lnk" "$INSTDIR\Naqaa.exe"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Run" "Naqaa" '"$INSTDIR\Naqaa.exe" --tray'
  WriteRegStr HKLM "${UNKEY}" "DisplayName" "نقاء"
  WriteRegStr HKLM "${UNKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNKEY}" "DisplayIcon" "$INSTDIR\Naqaa.exe"
  WriteRegStr HKLM "${UNKEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKLM "${UNKEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKLM "${UNKEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNKEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  SetShellVarContext all
  nsExec::Exec '"$INSTDIR\Naqaa.exe" --uninstall-service'
  Pop $0
  !insertmacro CloseApp
  Sleep 800
  Delete "$INSTDIR\Naqaa.exe"
  Delete "$INSTDIR\Naqaa-update.exe"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\wireguard.dll"
  Delete "$INSTDIR\wireguard-LICENSE.txt"
  Delete "$INSTDIR\tor\tor.exe"
  Delete "$INSTDIR\tor\geoip"
  Delete "$INSTDIR\tor\geoip6"
  Delete "$INSTDIR\tor\LICENSE.txt"
  RMDir "$INSTDIR\tor"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\نقاء.lnk"
  Delete "$DESKTOP\نقاء.lnk"
  DeleteRegValue HKLM "Software\Microsoft\Windows\CurrentVersion\Run" "Naqaa"
  DeleteRegKey HKLM "${UNKEY}"
  ReadEnvStr $1 ProgramData
  ${If} $1 != ""
    RMDir /r "$1\Naqaa"
  ${EndIf}
SectionEnd
