Unicode true
RequestExecutionLevel user
Name "OneCut"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\OneCut"
Icon "${STAGE}\OneCut.ico"
UninstallIcon "${STAGE}\OneCut.ico"
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "x64.nsh"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\OneCut"
!define MUI_ICON "${STAGE}\OneCut.ico"
!define MUI_UNICON "${STAGE}\OneCut.ico"

!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

!macro RequireClosed prefix
Function ${prefix}RequireClosed
    nsExec::ExecToStack '"$SYSDIR\tasklist.exe" /FI "IMAGENAME eq OneCut.exe" /FO CSV /NH'
    Pop $0
    Pop $1
    StrCmp $0 0 +4
    MessageBox MB_OK|MB_ICONEXCLAMATION "Unable to check whether OneCut is running." /SD IDOK
    SetErrorLevel 2
    Abort
    StrCpy $1 $1 12
    StrCmp $1 '"OneCut.exe"' 0 done
    MessageBox MB_OK|MB_ICONEXCLAMATION "Close OneCut before continuing. Then run this installer again." /SD IDOK
    SetErrorLevel 2
    Abort
done:
FunctionEnd
!macroend

!insertmacro RequireClosed ""
!insertmacro RequireClosed "un."

Function .onInit
    SetShellVarContext current
    ${If} ${RunningX64}
        SetRegView 64
    ${EndIf}
    Call RequireClosed
FunctionEnd

Function un.onInit
    SetShellVarContext current
    ${If} ${RunningX64}
        SetRegView 64
    ${EndIf}
    Call un.RequireClosed
FunctionEnd

Section "OneCut"
    SectionIn RO
    Call RequireClosed
    SetOutPath "$INSTDIR"
    File /r "${STAGE}\*"
    WriteUninstaller "$INSTDIR\Uninstall.exe"
    CreateShortCut "$SMPROGRAMS\OneCut.lnk" "$INSTDIR\onecut.exe"
    WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "OneCut"
    WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
    WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "OneCut"
    WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" '"$INSTDIR\onecut.exe",0'
    WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
    WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
    WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
    WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
    WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Section /o "Desktop shortcut"
    CreateShortCut "$DESKTOP\OneCut.lnk" "$INSTDIR\onecut.exe"
    WriteRegDWORD HKCU "${UNINSTALL_KEY}" "DesktopShortcut" 1
SectionEnd

Section "Uninstall"
    Call un.RequireClosed
    SetOutPath "$TEMP"
    Delete "$SMPROGRAMS\OneCut.lnk"
    ReadRegDWORD $0 HKCU "${UNINSTALL_KEY}" "DesktopShortcut"
    ${If} $0 == 1
        Delete "$DESKTOP\OneCut.lnk"
    ${EndIf}
    DeleteRegKey HKCU "${UNINSTALL_KEY}"
    Delete "$INSTDIR\onecut.exe"
    Delete "$INSTDIR\OneCut.ico"
    Delete "$INSTDIR\avcodec-62.dll"
    Delete "$INSTDIR\avformat-62.dll"
    Delete "$INSTDIR\avutil-60.dll"
    Delete "$INSTDIR\swscale-9.dll"
    Delete "$INSTDIR\swresample-6.dll"
    Delete "$INSTDIR\Uninstall.exe"
    RMDir /r "$INSTDIR\Helpers"
    RMDir /r "$INSTDIR\Resources"
    RMDir /r "$INSTDIR\Documentation"
    RMDir "$INSTDIR"
SectionEnd
