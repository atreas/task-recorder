; TaskRecorder-Setup.exe, made by "build.ps1 -Package".
;
; It installs for the person who runs it and needs no administrator rights.
; install.ps1 runs it without a window:
;
;   /VERYSILENT /SUPPRESSMSGBOXES   no window, no question
;   /MERGETASKS="startup,updates"   start at sign-in, install updates by
;                                   itself; "!startup" or "!updates" for not
;   /DIR="x:\folder"                another folder
;   /SELF=yes                       the recorder updates itself
;   /REOPEN=yes                     and its window was open

#ifndef Version
  #error Please use "build.ps1 -Package"
#endif

#define Name "Task Recorder"
#define Window "TaskRecorder.exe"
#define Recorder "TaskRecorderBackground.exe"
#define Home "https://github.com/atreas/task-recorder"

; The entry that starts the recorder at sign-in, and what Windows notes when
; someone turns it off elsewhere. internal/winapi/startup.go has the same.
#define StartupKey "Software\Microsoft\Windows\CurrentVersion\Run"
#define SwitchKey "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run"
#define StartupName "TaskRecorder"

; Whether it installs updates by itself. cmd/recorder/main.go has the same.
#define SettingsKey "Software\TaskRecorder"
#define UpdatesName "Updates"

[Setup]
AppId=io.github.atreas.task-recorder
AppName={#Name}
AppVersion={#Version}
AppPublisher=Task Recorder contributors
AppPublisherURL={#Home}
AppSupportURL={#Home}/issues
AppUpdatesURL={#Home}/releases
VersionInfoVersion={#Version}
SetupMutex=TaskRecorderSetup

SourceDir=..
OutputDir=dist\release
OutputBaseFilename=TaskRecorder-Setup
SolidCompression=yes

DefaultDirName={autopf}\TaskRecorder
PrivilegesRequired=lowest
SetupArchitecture=x64
ArchitecturesAllowed=x64os
MinVersion=10.0.18362
; Until the next sign-in, the recorder would inherit this from the setup, and
; could not follow a junction to a project on another drive.
RedirectionGuard=no
; The recorder has no window that Windows could close, so [Code] does it.
CloseApplications=no

; One page with two choices. An update shows what is set now, not what was
; chosen back then.
DisableDirPage=yes
DisableProgramGroupPage=yes
DisableReadyPage=yes
UsePreviousTasks=no

WizardStyle=modern dynamic
SetupIconFile=window\TaskRecorder\app.ico
WizardSmallImageFile=setup\icon.png
WizardSmallImageFileDynamicDark=setup\icon.png
WizardImageFile=setup\side.png
WizardImageFileDynamicDark=setup\side.png
UninstallDisplayName={#Name}
UninstallDisplayIcon={app}\{#Window}

[Messages]
WizardSelectTasks={#Name} {#Version}
SelectTasksDesc=See what uses your PC, now and up to seven days ago.
SelectTasksLabel2=Recording starts right away, and everything it records stays on this PC. It is installed for you only and needs no administrator rights.
FinishedHeadingLabel=Your PC is being recorded
FinishedLabel=Five small bars in the notification area show CPU, memory, disk, network and GPU. Click them to open the window.%n%nWindows may hide them behind the ^ arrow at first. Drag them onto the taskbar to keep them in sight.

[Tasks]
Name: startup; Description: "Start recording when I sign in to Windows"; Check: ShouldStartAtSignIn
Name: startup; Description: "Start recording when I sign in to Windows"; Check: not ShouldStartAtSignIn; Flags: unchecked
Name: updates; Description: "Install updates automatically"; Check: ShouldUpdate
Name: updates; Description: "Install updates automatically"; Check: not ShouldUpdate; Flags: unchecked

[Files]
Source: "dist\{#Window}"; DestDir: "{app}"; Flags: ignoreversion
Source: "dist\{#Recorder}"; DestDir: "{app}"; Flags: ignoreversion
Source: "LICENSE"; DestDir: "{app}"; DestName: "License.txt"

[Icons]
Name: "{autoprograms}\{#Name}"; Filename: "{app}\{#Window}"

[Registry]
; It can also be turned on and off in the program later, so the uninstaller has
; to remove the entry in any case.
Root: HKCU; Subkey: "{#StartupKey}"; ValueName: "{#StartupName}"; ValueType: string; ValueData: """{app}\{#Recorder}"" --background"; Flags: uninsdeletevalue; Tasks: startup
Root: HKCU; Subkey: "{#StartupKey}"; ValueName: "{#StartupName}"; ValueType: none; Flags: deletevalue uninsdeletevalue; Tasks: not startup
Root: HKCU; Subkey: "{#SwitchKey}"; ValueName: "{#StartupName}"; ValueType: none; Flags: deletevalue uninsdeletevalue dontcreatekey

Root: HKCU; Subkey: "{#SettingsKey}"; Flags: uninsdeletekeyifempty
Root: HKCU; Subkey: "{#SettingsKey}"; ValueName: "{#UpdatesName}"; ValueType: dword; ValueData: 1; Flags: uninsdeletevalue; Tasks: updates
Root: HKCU; Subkey: "{#SettingsKey}"; ValueName: "{#UpdatesName}"; ValueType: dword; ValueData: 0; Flags: uninsdeletevalue; Tasks: not updates

[Run]
; If someone runs the setup as administrator, the recorder still should not be
; one. Explorer starts it with the rights of the desktop, but passes no
; arguments on, so this also opens the window. A recorder that updates itself
; keeps the rights it had, and nobody sees anything.
Filename: "{app}\{#Recorder}"; Parameters: "--background"; Flags: nowait; Check: KeepsRights
Filename: "{win}\explorer.exe"; Parameters: """{app}\{#Recorder}"""; Flags: nowait; Check: not KeepsRights
Filename: "{app}\{#Window}"; Flags: nowait; Check: ShouldReopen
Filename: "{app}\{#Window}"; Description: "Open {#Name}"; Flags: postinstall nowait skipifsilent; Check: not IsAdmin

[Code]
const
  WM_CLOSE = $0010;
  StillRunning = '{#Name} is still running. Please right-click its five bars in the notification area, choose "Quit and stop recording", and try again.';

{ True for a first installation. An update leaves it as it is now. }
function ShouldStartAtSignIn: Boolean;
var
  Switch: AnsiString;
begin
  Result := not RegKeyExists(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{#SetupSetting("AppId")}_is1');
  if not Result and RegValueExists(HKCU, '{#StartupKey}', '{#StartupName}') then
    Result := not (RegQueryBinaryValue(HKCU, '{#SwitchKey}', '{#StartupName}', Switch) and
      (Length(Switch) > 0) and (Ord(Switch[1]) mod 2 = 1));
end;

function KeepsRights: Boolean;
begin
  Result := not IsAdmin or (ExpandConstant('{param:SELF|no}') = 'yes');
end;

function ShouldReopen: Boolean;
begin
  Result := ExpandConstant('{param:REOPEN|no}') = 'yes';
end;

{ True until someone turns it off. }
function ShouldUpdate: Boolean;
var
  Value: Cardinal;
begin
  Result := not RegQueryDWordValue(HKCU, '{#SettingsKey}', '{#UpdatesName}', Value) or (Value <> 0);
end;

{ Windows lets nobody write to a program that runs. }
function IsRunning(const Filename: String): Boolean;
begin
  Result := False;
  if FileExists(Filename) then
    try
      TFileStream.Create(Filename, fmOpenReadWrite or fmShareDenyNone).Free;
    except
      Result := True;
    end;
end;

{ Closes the window and ends the recorder the way their own menus do, so that
  the history is complete. A recorder in another folder has to end as well,
  because there can only be one. Asks again and again, because a window that is
  just opening does not listen yet. }
function EndTaskRecorder: Boolean;
var
  Tray: HWND;
  Attempt, Code: Integer;
begin
  for Attempt := 1 to 30 do
  begin
    Exec(ExpandConstant('{sys}\taskkill.exe'), '/im {#Window}', '', SW_HIDE, ewWaitUntilTerminated, Code);
    Tray := FindWindowByClassName('TaskRecorderTray');
    if Tray <> 0 then
      PostMessage(Tray, WM_CLOSE, 0, 0);
    Result := (Tray = 0) and
      not IsRunning(ExpandConstant('{app}\{#Recorder}')) and
      not IsRunning(ExpandConstant('{app}\{#Window}'));
    if Result then
      exit;
    Sleep(500);
  end;
end;

procedure CurPageChanged(Page: Integer);
begin
  if Page = wpSelectTasks then
    WizardForm.NextButton.Caption := SetupMessage(msgButtonInstall);
end;

const
  Registration = 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{#SetupSetting("AppId")}_is1';

var
  Interrupted: Boolean; { the recording, by this setup }
  Before: String;       { the version that was installed }
  WentBack: Boolean;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Interrupted := FindWindowByClassName('TaskRecorderTray') <> 0;
  if not EndTaskRecorder then
    Result := StillRunning;
end;

{ Copies both programs. }
function CopyPrograms(const Source, Destination: String): Boolean;
begin
  Result := CopyFile(ExpandConstant(Source + '\{#Window}'), ExpandConstant(Destination + '\{#Window}'), False) and
    CopyFile(ExpandConstant(Source + '\{#Recorder}'), ExpandConstant(Destination + '\{#Recorder}'), False);
end;

{ The recorder shows its bars when everything else has worked. }
function Records: Boolean;
var
  Attempt: Integer;
begin
  for Attempt := 1 to 100 do
  begin
    Result := FindWindowByClassName('TaskRecorderTray') <> 0;
    if Result then
      exit;
    Sleep(200);
  end;
end;

{ An update that nobody sees must not end the recording, and only a recorder
  that runs can get the next one. So if the new version does not start, for
  whatever reason, the one before comes back. }
procedure CurStepChanged(Step: TSetupStep);
var
  Code: Integer;
begin
  case Step of
    ssInstall:
      if not RegQueryStringValue(HKCU, Registration, 'DisplayVersion', Before) or not CopyPrograms('{app}', '{tmp}') then
        Before := '';
    ssPostInstall: { after [Run] }
      if (Before <> '') and not Records then
      begin
        Log('The new version does not start.');
        Exec(ExpandConstant('{sys}\taskkill.exe'), '/f /im {#Recorder}', '', SW_HIDE, ewWaitUntilTerminated, Code);
        Sleep(1000);
        WentBack := CopyPrograms('{tmp}', '{app}') and RegWriteStringValue(HKCU, Registration, 'DisplayVersion', Before);
      end
      else
        Interrupted := False;
  end;
end;

function GetCustomSetupExitCode: Integer;
begin
  if WentBack then
    Result := 100;
end;

{ If the recorder still runs, a second one ends by itself. }
procedure DeinitializeSetup;
var
  Code: Integer;
begin
  if Interrupted and KeepsRights then
    Exec(ExpandConstant('{app}\{#Recorder}'), '--background', '', SW_SHOWNORMAL, ewNoWait, Code)
  else if Interrupted then
    Exec(ExpandConstant('{win}\explorer.exe'), ExpandConstant('"{app}\{#Recorder}"'), '', SW_SHOWNORMAL, ewNoWait, Code);
end;

{ If the recorder does not end, nothing may be removed, or it would go on
  recording out of sight. That happens if someone started it as administrator.
  Abort makes the exit code 1. }
procedure CurUninstallStepChanged(Step: TUninstallStep);
var
  Recorded: String;
begin
  Recorded := ExpandConstant('{localappdata}\TaskRecorder');
  case Step of
    usAppMutexCheck:
      if not EndTaskRecorder then
      begin
        if not UninstallSilent then
          MsgBox(StillRunning, mbError, MB_OK);
        Abort;
      end;
    usPostUninstall:
      if not UninstallSilent and DirExists(Recorded) and
        (MsgBox('Do you also want to delete what was recorded, and your settings?', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES) then
        DelTree(Recorded, True, True, True);
  end;
end;
