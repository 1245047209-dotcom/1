#ifndef PayloadDir
  #error PayloadDir is required
#endif
#ifndef DistDir
  #error DistDir is required
#endif

[Setup]
AppId={{B9FD643E-E364-4B04-A497-F362A96D00CC}
AppName=Nexus 外设电量中心
AppVersion={#AppVersion}
AppVerName=Nexus 外设电量中心 {#ReleaseTag}
VersionInfoVersion={#AppVersion}
AppPublisher=1245047209-dotcom
AppPublisherURL=https://github.com/1245047209-dotcom/1
AppUpdatesURL=https://github.com/1245047209-dotcom/1/releases
DefaultDirName={localappdata}\Programs\Nexus
DefaultGroupName=Nexus 外设电量中心
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
DisableProgramGroupPage=yes
DisableDirPage=no
OutputDir={#DistDir}
OutputBaseFilename=Nexus-{#ReleaseTag}-Windows-x64-Setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
UninstallDisplayIcon={app}\assets\nexus.ico
SetupIconFile={#PayloadDir}\assets\nexus.ico
CloseApplications=no
RestartApplications=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "快捷方式"

[Files]
Source: "{#PayloadDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs; Excludes: "__pycache__\*,*.pyc,*.pyo"

[Icons]
Name: "{group}\Nexus 外设电量中心"; Filename: "{app}\native\NexusBackend.exe"; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"
Name: "{group}\Nexus 快速打开"; Filename: "{app}\native\NexusBackend.exe"; Parameters: "--keep-warm"; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"
Name: "{group}\Nexus 电量托盘"; Filename: "{app}\native\NexusBackend.exe"; Parameters: "--tray"; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"
Name: "{group}\检查 Nexus 更新"; Filename: "{app}\native\NexusBackend.exe"; Parameters: "--updates"; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"
Name: "{group}\卸载 Nexus"; Filename: "{uninstallexe}"
Name: "{autodesktop}\Nexus 外设电量中心"; Filename: "{app}\native\NexusBackend.exe"; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"; Tasks: desktopicon
Name: "{autodesktop}\Nexus 电量托盘"; Filename: "{app}\native\NexusBackend.exe"; Parameters: "--tray"; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\native\NexusBackend.exe"; WorkingDir: "{app}"; Description: "打开 Nexus 外设电量中心"; Flags: nowait postinstall skipifsilent
Filename: "{app}\native\NexusBackend.exe"; Parameters: "--tray"; WorkingDir: "{app}"; Description: "启动电量托盘"; Flags: nowait postinstall skipifsilent

[UninstallRun]
Filename: "{app}\native\NexusBackend.exe"; Parameters: "--uninstall"; WorkingDir: "{app}"; Flags: runhidden waituntilterminated skipifdoesntexist; RunOnceId: "NexusGoShutdown"

[Code]
var
  LegacyInstall: Boolean;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  GoPath, PythonPath, HelperPath: String;
  ExitCode: Integer;
begin
  Result := '';
  GoPath := ExpandConstant('{app}\native\NexusBackend.exe');
  if FileExists(GoPath) then
    if (not Exec(GoPath, '--shutdown', ExpandConstant('{app}'), SW_HIDE, ewWaitUntilTerminated, ExitCode)) or (ExitCode <> 0) then
    begin
      Result := '请先退出 Nexus 主窗口和托盘，再重新安装。';
      Exit;
    end;
  PythonPath := ExpandConstant('{app}\runtime\python.exe');
  HelperPath := ExpandConstant('{app}\installer_helper.py');
  LegacyInstall := FileExists(PythonPath) and FileExists(HelperPath);
  if LegacyInstall then
    if (not Exec(PythonPath, '-B "' + HelperPath + '"', ExpandConstant('{app}'), SW_HIDE, ewWaitUntilTerminated, ExitCode)) or (ExitCode <> 0) then
      Result := '请先退出旧版 Nexus 主窗口和托盘，再重新安装。';
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  GoPath, RuntimePath: String;
  ExitCode: Integer;
begin
  if (CurStep <> ssPostInstall) or (not LegacyInstall) then
    Exit;
  GoPath := ExpandConstant('{app}\native\NexusBackend.exe');
  if (not Exec(GoPath, '--migrate-autostart', ExpandConstant('{app}'), SW_HIDE, ewWaitUntilTerminated, ExitCode)) or (ExitCode <> 0) then
  begin
    Log('Nexus could not migrate the existing startup shortcut.');
    Exit;
  end;
  RuntimePath := ExpandConstant('{app}\runtime');
  if not DelTree(RuntimePath, True, True, True) then
    Log('Nexus could not remove the legacy Python runtime.');
#include "legacy_cleanup.iss"
end;
