; Omni Web Server installer (NSIS 3). Build with build.sh or:
;   makensis -DVERSION=1.1.0 -DSRCDIR=..\dist\OmniWebServer installer\omni.nsi
;
; Silent install:  OmniWebServer-Setup.exe /S /WWW=D:\Projects [/NOPATH] /D=C:\OmniWebServer
; Update from the dashboard (replaces the programs, keeps every choice, starts them again):
;   OmniWebServer-Setup.exe /S /UPDATE [/ELEVATED] /D=C:\OmniWebServer
; (/D must be last and unquoted, as with every NSIS installer)

Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma

!ifndef VERSION
  !define VERSION "1.10.0"
!endif
!ifndef SRCDIR
  !define SRCDIR "..\dist\OmniWebServer"
!endif
!ifndef OUTFILE
  !define OUTFILE "..\dist\OmniWebServer-${VERSION}-Setup.exe"
!endif

!define APPNAME   "Omni Web Server"
!define APPKEY    "OmniWebServer"
!define APPEXE    "ows.exe"
!define APPEXEW   "owsw.exe" ; the server without a console window: autostart
!define APPGUI    "OmniDesktop.exe" ; the window: shortcuts (starts the server when needed)
; names before the omni -> ows rename, removed on upgrade
!define OLDEXE    "omni.exe"
!define OLDEXEW   "omniw.exe"
!searchparse "${VERSION}" "" VERSIONMAJOR "." VERSIONMINOR "."
!define UNINSTKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APPKEY}"

Name "${APPNAME}"
OutFile "${OUTFILE}"
InstallDir "C:\OmniWebServer"
InstallDirRegKey HKLM "${UNINSTKEY}" "InstallLocation"
RequestExecutionLevel admin
BrandingText "${APPNAME} ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${APPNAME}"
VIAddVersionKey "FileDescription" "${APPNAME} Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "${APPNAME}"

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
!include "WordFunc.nsh"
!include "Sections.nsh"

Var WWWDir
Var Update   ; "1": started by "Update now"
Var Elevated ; "1": the server ran as administrator
Var Pending
Var StartMenuFolder
Var MigrateKind
Var MigrateRoot
Var MigrateName

!define MUI_ICON "..\favicons\favicon.ico"
!define MUI_UNICON "..\favicons\favicon.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "wizard.bmp"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "wizard.bmp"
!define MUI_HEADERIMAGE
!define MUI_HEADERIMAGE_RIGHT
!define MUI_HEADERIMAGE_BITMAP "header.bmp"
!define MUI_HEADERIMAGE_UNBITMAP "header.bmp"
!define MUI_ABORTWARNING
!define MUI_COMPONENTSPAGE_SMALLDESC
!define MUI_LANGDLL_REGISTRY_ROOT HKCU
!define MUI_LANGDLL_REGISTRY_KEY "Software\${APPKEY}"
!define MUI_LANGDLL_REGISTRY_VALUENAME "InstallerLanguage"

; ---- pages ----
!insertmacro MUI_PAGE_WELCOME

; 1) where the program goes
!define MUI_PAGE_HEADER_TEXT "$(PageAppTitle)"
!define MUI_PAGE_HEADER_SUBTEXT "$(PageAppSub)"
!define MUI_DIRECTORYPAGE_TEXT_TOP "$(PageAppTop)"
!insertmacro MUI_PAGE_DIRECTORY

; 2) where the projects (www) go - a separate choice
!define MUI_PAGE_HEADER_TEXT "$(PageWWWTitle)"
!define MUI_PAGE_HEADER_SUBTEXT "$(PageWWWSub)"
!define MUI_DIRECTORYPAGE_TEXT_TOP "$(PageWWWTop)"
!define MUI_DIRECTORYPAGE_TEXT_DESTINATION "$(PageWWWDest)"
!define MUI_DIRECTORYPAGE_VARIABLE $WWWDir
!define MUI_PAGE_CUSTOMFUNCTION_PRE WWWPagePre
!insertmacro MUI_PAGE_DIRECTORY

!define MUI_PAGE_CUSTOMFUNCTION_LEAVE ComponentsLeave
!insertmacro MUI_PAGE_COMPONENTS

!define MUI_STARTMENUPAGE_DEFAULTFOLDER "${APPNAME}"
!define MUI_STARTMENUPAGE_REGISTRY_ROOT HKLM
!define MUI_STARTMENUPAGE_REGISTRY_KEY "${UNINSTKEY}"
!define MUI_STARTMENUPAGE_REGISTRY_VALUENAME "StartMenuFolder"
!insertmacro MUI_PAGE_STARTMENU Application $StartMenuFolder

!insertmacro MUI_PAGE_INSTFILES

!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_FUNCTION RunApp
!define MUI_FINISHPAGE_RUN_TEXT "$(FinishRun)"
!define MUI_FINISHPAGE_SHOWREADME "$INSTDIR\README.md"
!define MUI_FINISHPAGE_SHOWREADME_NOTCHECKED
!define MUI_FINISHPAGE_SHOWREADME_TEXT "$(FinishReadme)"
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Bulgarian"
!insertmacro MUI_RESERVEFILE_LANGDLL

; ---- strings (English / Bulgarian) ----
LangString PageAppTitle ${LANG_ENGLISH} "Program folder"
LangString PageAppTitle ${LANG_BULGARIAN} "Папка на програмата"
LangString PageAppSub ${LANG_ENGLISH} "Where Omni Web Server, Apache, PHP and MySQL are installed."
LangString PageAppSub ${LANG_BULGARIAN} "Къде се инсталират Omni Web Server, Apache, PHP и MySQL."
LangString PageAppTop ${LANG_ENGLISH} "Omni Web Server keeps the web server, PHP versions, databases and logs in this folder. Choose a short path without spaces, e.g. C:\OmniWebServer (Program Files is not recommended: it is read-only for normal users)."
LangString PageAppTop ${LANG_BULGARIAN} "Omni Web Server пази уеб сървъра, PHP версиите, базите данни и логовете в тази папка. Изберете кратък път без интервали, напр. C:\OmniWebServer (Program Files не се препоръчва: там обикновените потребители нямат право на запис)."
LangString PageWWWTitle ${LANG_ENGLISH} "Projects folder (www)"
LangString PageWWWTitle ${LANG_BULGARIAN} "Папка с проектите (www)"
LangString PageWWWSub ${LANG_ENGLISH} "Where your websites live. It can be anywhere, also on another drive."
LangString PageWWWSub ${LANG_BULGARIAN} "Къде са вашите сайтове. Може да е навсякъде, включително на друг диск."
LangString PageWWWTop ${LANG_ENGLISH} "Every folder inside becomes http://<folder>.test automatically (Laravel projects are served from public/). Uninstalling never deletes this folder."
LangString PageWWWTop ${LANG_BULGARIAN} "Всяка папка вътре автоматично става http://<папка>.test (Laravel проектите се обслужват от public/). Деинсталирането никога не изтрива тази папка."
LangString PageWWWDest ${LANG_ENGLISH} "Projects folder"
LangString PageWWWDest ${LANG_BULGARIAN} "Папка с проекти"
LangString FinishRun ${LANG_ENGLISH} "Start Omni Web Server"
LangString FinishRun ${LANG_BULGARIAN} "Стартирай Omni Web Server"
LangString FinishReadme ${LANG_ENGLISH} "Show the README"
LangString FinishReadme ${LANG_BULGARIAN} "Покажи README"
LangString UnDeleteData ${LANG_ENGLISH} "Also delete databases, downloaded components (Apache, PHP, MySQL, ...), certificates, logs and settings?$\r$\n$\r$\nYour projects folder ($WWWDir) is never deleted."
LangString UnDeleteData ${LANG_BULGARIAN} "Да се изтрият ли и базите данни, изтеглените компоненти (Apache, PHP, MySQL, ...), сертификатите, логовете и настройките?$\r$\n$\r$\nПапката с проекти ($WWWDir) никога не се изтрива."
LangString NeedWin10 ${LANG_ENGLISH} "Omni Web Server needs 64-bit Windows 10 or 11."
LangString NeedWin10 ${LANG_BULGARIAN} "Omni Web Server изисква 64-битов Windows 10 или 11."
LangString VCRedist ${LANG_ENGLISH} "Installing the Microsoft Visual C++ Redistributable..."
LangString VCRedist ${LANG_BULGARIAN} "Инсталиране на Microsoft Visual C++ Redistributable..."

LangString WebView2 ${LANG_ENGLISH} "Installing Microsoft Edge WebView2 (shows the window)..."
LangString WebView2 ${LANG_BULGARIAN} "Инсталиране на Microsoft Edge WebView2 (показва прозореца)..."
LangString DescCore ${LANG_ENGLISH} "Desktop window, CLI (ows), automatic vhosts, wildcard DNS and HTTPS."
LangString DescCore ${LANG_BULGARIAN} "Прозорец на програмата, команден ред (ows), автоматични vhost-ове, wildcard DNS и HTTPS."
LangString DescPath ${LANG_ENGLISH} "Every terminal (cmd, PowerShell, Git Bash) and IDE can run php, composer, mysql and ows with the same PHP and php.ini as the web server. Can be changed later in Settings."
LangString DescPath ${LANG_BULGARIAN} "Всеки терминал (cmd, PowerShell, Git Bash) и IDE може да пуска php, composer, mysql и ows със същия PHP и php.ini като уеб сървъра. Може да се промени по-късно в Настройки."
LangString DescVC ${LANG_ENGLISH} "Runtime needed by Apache, PHP and MySQL (skipped when already installed)."
LangString DescVC ${LANG_BULGARIAN} "Нужен на Apache, PHP и MySQL (пропуска се, ако вече е инсталиран)."
LangString DescStack ${LANG_ENGLISH} "Downloaded automatically on the first start, so you get a working server right away."
LangString DescStack ${LANG_BULGARIAN} "Изтеглят се автоматично при първото стартиране, за да имате работещ сървър веднага."
LangString DescAdmin ${LANG_ENGLISH} "The server and every site run with full rights on this PC: one Windows prompt at the start, none later for hosts/DNS changes. Without it Windows asks when they change."
LangString DescAdmin ${LANG_BULGARIAN} "Сървърът и всички сайтове работят с пълни права върху компютъра: един въпрос от Windows при стартиране и без допълнителни за hosts/DNS. Без тази опция Windows пита, когато те се променят."
LangString DescDesktop ${LANG_ENGLISH} "Desktop shortcut."
LangString DescDesktop ${LANG_BULGARIAN} "Пряк път на работния плот."
LangString DescUpdates ${LANG_ENGLISH} "Asks GitHub, windows.php.net, endoflife.date, mysql.com, apachelounge.com and getcomposer.org for new versions. Nothing about you or your projects is sent, and nothing is installed by itself."
LangString DescUpdates ${LANG_BULGARIAN} "Пита GitHub, windows.php.net, endoflife.date, mysql.com, apachelounge.com и getcomposer.org за нови версии. Не изпраща нищо за вас или проектите ви и не инсталира нищо само."
LangString DescAutorun ${LANG_ENGLISH} "Start Omni Web Server in the background when you sign in."
LangString DescAutorun ${LANG_BULGARIAN} "Стартирай Omni Web Server във фонов режим при влизане в Windows."

LangString ImportFrom ${LANG_ENGLISH} "Import from"
LangString ImportFrom ${LANG_BULGARIAN} "Импорт от"
LangString DescImport ${LANG_ENGLISH} "Copy the projects and databases of your current local server and replace it. You will see every step before anything happens."
LangString DescImport ${LANG_BULGARIAN} "Копира проектите и базите данни от сегашния ви локален сървър и заема мястото му. Ще видите всяка стъпка, преди да започне."
LangString ImportSteps ${LANG_ENGLISH} "On its first start Omni Web Server will import from $MigrateName ($MigrateRoot):$\r$\n$\r$\n1. Install what is missing: Apache, the PHP version $MigrateName uses, and MySQL.$\r$\n2. Stop $MigrateName and its servers. Its Windows services are set to manual start.$\r$\n3. Copy its projects to your projects folder (projects that already exist are skipped).$\r$\n4. Export its databases with its own MySQL and import them, keeping the same root password so your .env files keep working.$\r$\n5. Remove its hosts entries, its PHP/MySQL/Composer PATH entries and its startup entry.$\r$\n6. Start Apache and MySQL on the standard ports 80 and 3306.$\r$\n$\r$\nNothing is deleted: $MigrateName stays installed with its data, and you can uninstall it afterwards.$\r$\n$\r$\nContinue?"
LangString ImportSteps ${LANG_BULGARIAN} "При първото стартиране Omni Web Server ще импортира от $MigrateName ($MigrateRoot):$\r$\n$\r$\n1. Инсталира липсващото: Apache, същата PHP версия като в $MigrateName и MySQL.$\r$\n2. Спира $MigrateName и неговите сървъри. Windows услугите му се превключват на ръчно стартиране.$\r$\n3. Копира проектите му в папката с проекти (вече съществуващите се пропускат).$\r$\n4. Експортира базите данни със собствения му MySQL и ги импортира, като запазва същата root парола, за да работят .env файловете ви.$\r$\n5. Премахва неговите записи в hosts, PHP/MySQL/Composer пътищата му от PATH и автоматичното му стартиране.$\r$\n6. Стартира Apache и MySQL на стандартните портове 80 и 3306.$\r$\n$\r$\nНищо не се изтрива: $MigrateName остава инсталиран с данните си и можете да го деинсталирате после.$\r$\n$\r$\nПродължаване?"
; ---- helpers ----

!macro AddPending ITEM
  ${If} $Pending == ""
    StrCpy $Pending "${ITEM}"
  ${Else}
    StrCpy $Pending "$Pending,${ITEM}"
  ${EndIf}
!macroend

Function .onInit
  ${IfNot} ${RunningX64}
  ${OrIfNot} ${AtLeastWin10}
    MessageBox MB_ICONSTOP "$(NeedWin10)"
    Abort
  ${EndIf}
  SetRegView 64
  !insertmacro MUI_LANGDLL_DISPLAY
  ; Upgrades keep the previous projects folder.
  ReadRegStr $WWWDir HKCU "Software\${APPKEY}" "WWWDir"
  ; /WWW=<folder> on the command line (silent installs)
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/WWW=" $1
  ${IfNot} ${Errors}
    StrCpy $WWWDir $1
  ${EndIf}
  ClearErrors
  ${GetOptions} $0 "/UPDATE" $1
  ${IfNot} ${Errors}
    StrCpy $Update "1"
    ClearErrors
    ${GetOptions} $0 "/ELEVATED" $1
    ${IfNot} ${Errors}
      StrCpy $Elevated "1"
    ${EndIf}
    Call OnlyPrograms
    Return
  ${EndIf}
  Call DetectOldStack
  Call KeepAutorun
  Call KeepPath
  Call KeepUpdates
  Call KeepAdmin
FunctionEnd

Function WWWPagePre
  ${If} $WWWDir == ""
    StrCpy $WWWDir "$INSTDIR\www"
  ${EndIf}
FunctionEnd

; ---- sections ----

Section "!Omni Web Server" SecCore
  SectionIn RO
  SetShellVarContext current
  ${If} $WWWDir == ""
    StrCpy $WWWDir "$INSTDIR\www"
  ${EndIf}

  ; Upgrade: stop a running instance so its exe can be replaced (older versions: omni.exe).
  ${If} ${FileExists} "$INSTDIR\${APPEXE}"
    nsExec::Exec '"$INSTDIR\${APPEXE}" quit'
    Pop $0
    Sleep 2500
  ${ElseIf} ${FileExists} "$INSTDIR\${OLDEXE}"
    nsExec::Exec '"$INSTDIR\${OLDEXE}" quit'
    Pop $0
    Sleep 2500
  ${EndIf}

  ; A large database takes longer to close: wait until the programs can be replaced.
  ${For} $1 1 60
    ClearErrors
    ${If} ${FileExists} "$INSTDIR\${APPEXE}"
      FileOpen $0 "$INSTDIR\${APPEXE}" a
      ${IfNot} ${Errors}
        FileClose $0
      ${EndIf}
    ${EndIf}
    ${IfNot} ${Errors}
    ${AndIf} ${FileExists} "$INSTDIR\${APPEXEW}"
      FileOpen $0 "$INSTDIR\${APPEXEW}" a
      ${IfNot} ${Errors}
        FileClose $0
      ${EndIf}
    ${EndIf}
    ${IfNot} ${Errors}
      ${ExitFor}
    ${EndIf}
    Sleep 1000
  ${Next}

  ; An open window would keep its exe locked.
  nsExec::Exec 'taskkill /F /IM "${APPGUI}"'
  Pop $0

  SetOutPath "$INSTDIR"
  File "${SRCDIR}\${APPEXE}"
  File "${SRCDIR}\${APPEXEW}"
  File "${SRCDIR}\${APPGUI}"
  File "${SRCDIR}\README.md"
  File "${SRCDIR}\LICENSE"
  File "${SRCDIR}\CREDITS.md"
  File /oname=omni.ico "..\favicons\favicon.ico"
  ; The command was renamed omni -> ows; shortcuts and autostart are rewritten below.
  Delete "$INSTDIR\${OLDEXE}"
  Delete "$INSTDIR\${OLDEXEW}"
  WriteUninstaller "$INSTDIR\uninstall.exe"

  ; Part of Windows 11 and of most Windows 10 PCs; the window needs it.
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    DetailPrint "$(WebView2)"
    nsExec::ExecToLog `powershell -NoProfile -ExecutionPolicy Bypass -Command "$$ProgressPreference='SilentlyContinue'; Invoke-WebRequest -UseBasicParsing 'https://go.microsoft.com/fwlink/p/?LinkId=2124703' -OutFile '$TEMP\MicrosoftEdgeWebview2Setup.exe'"`
    Pop $0
    ExecWait '"$TEMP\MicrosoftEdgeWebview2Setup.exe" /silent /install' $0
    Delete "$TEMP\MicrosoftEdgeWebview2Setup.exe"
  ${EndIf}

  ; Programs and Features entry
  WriteRegStr HKLM "${UNINSTKEY}" "DisplayName" "${APPNAME}"
  WriteRegStr HKLM "${UNINSTKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINSTKEY}" "Publisher" "${APPNAME}"
  WriteRegStr HKLM "${UNINSTKEY}" "DisplayIcon" "$INSTDIR\omni.ico"
  WriteRegStr HKLM "${UNINSTKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINSTKEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKLM "${UNINSTKEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegStr HKLM "${UNINSTKEY}" "URLInfoAbout" "https://github.com/spasimirkirov/omni-web-server"
  WriteRegDWORD HKLM "${UNINSTKEY}" "VersionMajor" ${VERSIONMAJOR}
  WriteRegDWORD HKLM "${UNINSTKEY}" "VersionMinor" ${VERSIONMINOR}
  WriteRegDWORD HKLM "${UNINSTKEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINSTKEY}" "NoRepair" 1
  ; Size of the installed program only (KB). Never measure $INSTDIR: it can hold
  ; www with node_modules, which takes NSIS many minutes to walk.
  SectionGetSize ${SecCore} $0
  WriteRegDWORD HKLM "${UNINSTKEY}" "EstimatedSize" "$0"
SectionEnd

Section "Visual C++ Redistributable (x64)" SecVC
  ${IfNot} ${FileExists} "$SYSDIR\vcruntime140_1.dll"
    DetailPrint "$(VCRedist)"
    nsExec::ExecToLog `powershell -NoProfile -ExecutionPolicy Bypass -Command "$$ProgressPreference='SilentlyContinue'; Invoke-WebRequest -UseBasicParsing https://aka.ms/vs/17/release/vc_redist.x64.exe -OutFile '$TEMP\vc_redist.x64.exe'"`
    Pop $0
    ExecWait '"$TEMP\vc_redist.x64.exe" /install /quiet /norestart' $0
    Delete "$TEMP\vc_redist.x64.exe"
  ${EndIf}
SectionEnd

SectionGroup /e "Web stack (downloaded on first start)" SecStack
  Section "Apache 2.4" SecApache
    !insertmacro AddPending "apache"
  SectionEnd
  Section "PHP (latest)" SecPHP
    !insertmacro AddPending "php"
  SectionEnd
  Section "MySQL 8.4" SecMySQL
    !insertmacro AddPending "mysql"
  SectionEnd
  Section /o "MariaDB 11.4 (instead of MySQL)" SecMariaDB
    !insertmacro AddPending "mariadb"
  SectionEnd
  Section "Composer" SecComposer
    !insertmacro AddPending "composer"
  SectionEnd
  Section "Mailpit (mail catcher)" SecMailpit
    !insertmacro AddPending "mailpit"
  SectionEnd
SectionGroupEnd
; Optional extras (Redis, Adminer, developer apps) are installed later from
; the dashboard, so the installer stays short. Node.js and Python are among
; them: they are installed system-wide, not inside the server's folder.

Section /o "Import from Laragon / XAMPP" SecImport
  !insertmacro AddPending "migrate:$MigrateKind"
SectionEnd

Section "Add php, composer, mysql and ows to PATH" SecPath
  ; read in the Finalize section below (ows init --path on|off)
SectionEnd

Section /o "Run as administrator (not recommended)" SecAdmin
  ; read in the Finalize section below (ows init --admin on|off)
SectionEnd

Section "Desktop shortcut" SecDesktop
SectionEnd

Section /o "Start with Windows" SecAutorun
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "${APPKEY}" '"$INSTDIR\${APPEXEW}" serve --no-browser'
SectionEnd

Section "Check for updates once a day" SecUpdates
  ; read in the Finalize section below (ows init --updates on|off)
SectionEnd

; Runs last: shortcuts, then settings + PATH + registry through omni init.
Section "-Finalize"
  SetShellVarContext current
  ${If} $Update == "1"
    ; Shortcuts, PATH and settings stay as they are.
    nsExec::ExecToLog '"$INSTDIR\${APPEXE}" --root "$INSTDIR" init'
    Pop $0
    Call Protect
    ; Not when the server stops running as administrator, as it does once with 1.9.4.
    nsExec::Exec '"$SYSDIR\findstr.exe" /R /C:"run_as_admin.: *true" "$INSTDIR\omni.json"'
    Pop $0
    ${If} $Elevated == "1"
    ${AndIf} $0 == 0
      ; "connect" starts the server, elevated like this installer, and waits for it.
      nsExec::Exec '"$INSTDIR\${APPEXE}" --root "$INSTDIR" connect'
      Pop $0
    ${EndIf}
    Call RunApp ; starts the server when it does not run yet
    Return
  ${EndIf}
  !insertmacro MUI_STARTMENU_WRITE_BEGIN Application
    CreateDirectory "$SMPROGRAMS\$StartMenuFolder"
    CreateShortCut "$SMPROGRAMS\$StartMenuFolder\${APPNAME}.lnk" "$INSTDIR\${APPGUI}" "" "$INSTDIR\omni.ico"
    CreateShortCut "$SMPROGRAMS\$StartMenuFolder\Projects (www).lnk" "$WWWDir"
    CreateShortCut "$SMPROGRAMS\$StartMenuFolder\Uninstall ${APPNAME}.lnk" "$INSTDIR\uninstall.exe"
  !insertmacro MUI_STARTMENU_WRITE_END
  ${If} ${SectionIsSelected} ${SecDesktop}
    CreateShortCut "$DESKTOP\${APPNAME}.lnk" "$INSTDIR\${APPGUI}" "" "$INSTDIR\omni.ico"
  ${EndIf}

  CreateDirectory "$WWWDir"
  ; Creates omni.json, the www folder, bin\shims (on PATH when chosen) and HKCU\Software\OmniWebServer.
  StrCpy $1 "off"
  ${If} ${SectionIsSelected} ${SecPath}
    StrCpy $1 "on"
  ${EndIf}
  StrCpy $2 "off"
  ${If} ${SectionIsSelected} ${SecAdmin}
    StrCpy $2 "on"
  ${EndIf}
  StrCpy $3 "off"
  ${If} ${SectionIsSelected} ${SecUpdates}
    StrCpy $3 "on"
  ${EndIf}
  nsExec::ExecToLog '"$INSTDIR\${APPEXE}" --root "$INSTDIR" init --www "$WWWDir" --install "$Pending" --path $1 --admin $2 --updates $3'
  Pop $0
  Call Protect
  WriteRegStr HKCU "Software\${APPKEY}" "WWWDir" "$WWWDir"
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecCore} "$(DescCore)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecVC} "$(DescVC)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecStack} "$(DescStack)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecImport} "$(DescImport)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecPath} "$(DescPath)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecAdmin} "$(DescAdmin)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} "$(DescDesktop)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecAutorun} "$(DescAutorun)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecUpdates} "$(DescUpdates)"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

; Other users of the PC may not change the folder, and only administrators the programs.
Function Protect
  nsExec::ExecToLog '"$INSTDIR\${APPEXE}" --root "$INSTDIR" protect'
  Pop $0
  ; The helper that changes the hosts file and the DNS rule (helper.go).
  SetOutPath "$PROGRAMFILES64\Omni Web Server Helper"
  File /oname=ows-helper.exe "${SRCDIR}\${APPEXE}"
  SetOutPath "$INSTDIR"
  nsExec::ExecToLog '"$PROGRAMFILES64\Omni Web Server Helper\ows-helper.exe" --root "$INSTDIR" helper-install'
  Pop $0
FunctionEnd

; Through Explorer: the window runs as the normal user, not elevated like Setup.
Function RunApp
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\${APPGUI}"'
FunctionEnd

; ---- Laragon / XAMPP import ----

; Shows the import option only when omni.exe finds Laragon or XAMPP
; ("omni migrate detect" prints "kind|root" per installation).
Function DetectOldStack
  SectionSetText ${SecImport} ""
  InitPluginsDir
  File /oname=$PLUGINSDIR\ows-detect.exe "${SRCDIR}\${APPEXE}"
  nsExec::ExecToStack '"$PLUGINSDIR\ows-detect.exe" --root "$PLUGINSDIR" migrate detect'
  Pop $0
  Pop $1
  ${If} $0 != 0
  ${OrIf} $1 == ""
    Return
  ${EndIf}
  ${WordFind} "$1" "$\n" "+1" $2
  ${WordFind} "$2" "$\r" "+1" $2
  ${WordFind} "$2" "|" "+1" $MigrateKind
  ${WordFind} "$2" "|" "+2" $MigrateRoot
  ${If} $MigrateKind == "xampp"
    StrCpy $MigrateName "XAMPP"
  ${ElseIf} $MigrateKind == "laragon"
    StrCpy $MigrateName "Laragon"
  ${Else}
    Return
  ${EndIf}
  SectionSetText ${SecImport} "$(ImportFrom) $MigrateName ($MigrateRoot)"
  ; Preselected on a fresh install; an upgrade does not import again by itself.
  ${IfNot} ${FileExists} "$INSTDIR\omni.json"
    !insertmacro SelectSection ${SecImport}
  ${EndIf}
FunctionEnd

; Upgrades keep "Start with Windows" if it was on. Defined after the sections
; so that ${SecAutorun} is known.
Function KeepAutorun
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "${APPKEY}"
  ${If} $0 != ""
    !insertmacro SelectSection ${SecAutorun}
  ${EndIf}
FunctionEnd

; An upgrade keeps the daily check off when it was turned off in Settings.
Function KeepUpdates
  ${If} ${FileExists} "$INSTDIR\omni.json"
    nsExec::Exec '"$SYSDIR\findstr.exe" /R /C:"skip_update_check.: *true" "$INSTDIR\omni.json"'
    Pop $0
    ${If} $0 == 0
      !insertmacro UnselectSection ${SecUpdates}
    ${EndIf}
  ${EndIf}
FunctionEnd

; Off by default since 1.9.4; an upgrade keeps it on only when it was chosen after that.
Function KeepAdmin
  ${If} ${FileExists} "$INSTDIR\omni.json"
    nsExec::Exec '"$SYSDIR\findstr.exe" /R /C:"admin_reset.: *true" "$INSTDIR\omni.json"'
    Pop $0
    nsExec::Exec '"$SYSDIR\findstr.exe" /R /C:"run_as_admin.: *true" "$INSTDIR\omni.json"'
    Pop $1
    ${If} $0 == 0
    ${AndIf} $1 == 0
      !insertmacro SelectSection ${SecAdmin}
    ${EndIf}
  ${EndIf}
FunctionEnd

; PATH is on by default. An upgrade keeps the current choice (the shims folder
; is on the user PATH or not); /NOPATH turns it off for silent installs.
Function KeepPath
  ${If} ${FileExists} "$INSTDIR\omni.json"
    ReadRegStr $0 HKCU "Environment" "Path"
    ClearErrors
    ${WordFind} "$0" "$INSTDIR\bin\shims" "E+1{" $1
    ${If} ${Errors}
      !insertmacro UnselectSection ${SecPath}
    ${EndIf}
  ${EndIf}
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/NOPATH" $1
  ${IfNot} ${Errors}
    !insertmacro UnselectSection ${SecPath}
  ${EndIf}
FunctionEnd

; An update installs no components and changes no choices.
Function OnlyPrograms
  !insertmacro UnselectSection ${SecApache}
  !insertmacro UnselectSection ${SecPHP}
  !insertmacro UnselectSection ${SecMySQL}
  !insertmacro UnselectSection ${SecComposer}
  !insertmacro UnselectSection ${SecMailpit}
  !insertmacro UnselectSection ${SecPath}
  !insertmacro UnselectSection ${SecAdmin}
  !insertmacro UnselectSection ${SecDesktop}
  !insertmacro UnselectSection ${SecUpdates}
FunctionEnd

; Lists every step before the user commits to the import.
Function ComponentsLeave
  ${If} ${SectionIsSelected} ${SecImport}
    MessageBox MB_OKCANCEL|MB_ICONINFORMATION "$(ImportSteps)" IDOK +2
    Abort
  ${EndIf}
FunctionEnd

; ---- uninstaller ----

Function un.onInit
  SetRegView 64
  !insertmacro MUI_UNGETLANGUAGE
  ReadRegStr $WWWDir HKCU "Software\${APPKEY}" "WWWDir"
FunctionEnd

Section "Uninstall"
  SetShellVarContext current
  ; Stops the server and removes hosts entries, the DNS rule, the PATH entry and registry values.
  nsExec::ExecToLog '"$INSTDIR\${APPEXE}" --root "$INSTDIR" cleanup'
  Pop $0
  nsExec::ExecToLog '"$PROGRAMFILES64\Omni Web Server Helper\ows-helper.exe" helper-remove'
  Delete "$PROGRAMFILES64\Omni Web Server Helper\ows-helper.exe"
  RMDir "$PROGRAMFILES64\Omni Web Server Helper"
  Pop $0
  nsExec::Exec 'taskkill /F /IM "${APPGUI}"'
  Pop $0

  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "$(UnDeleteData)" /SD IDNO IDNO keepdata
    RMDir /r "$INSTDIR\bin"
    RMDir /r "$INSTDIR\etc"
    RMDir /r "$INSTDIR\data"
    RMDir /r "$INSTDIR\logs"
    RMDir /r "$INSTDIR\tmp"
    Delete "$INSTDIR\omni.json"
    ; the window's own data: size, position, last tab
    RMDir /r "$LOCALAPPDATA\dev.omniwebserver.desktop"
    RMDir /r "$APPDATA\dev.omniwebserver.desktop"
  keepdata:

  Delete "$INSTDIR\${APPEXE}"
  Delete "$INSTDIR\${APPEXEW}"
  Delete "$INSTDIR\${APPGUI}"
  Delete "$INSTDIR\${OLDEXE}"
  Delete "$INSTDIR\${OLDEXEW}"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\CREDITS.md"
  Delete "$INSTDIR\omni.ico"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR\www"   ; only when empty
  RMDir "$INSTDIR"       ; only when empty

  !insertmacro MUI_STARTMENU_GETFOLDER Application $StartMenuFolder
  RMDir /r "$SMPROGRAMS\$StartMenuFolder"
  Delete "$DESKTOP\${APPNAME}.lnk"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "${APPKEY}"
  DeleteRegKey HKCU "Software\${APPKEY}"
  DeleteRegKey HKLM "${UNINSTKEY}"
SectionEnd
