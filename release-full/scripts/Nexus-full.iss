#ifndef PayloadDir
  #error PayloadDir is required
#endif
#ifndef DistDir
  #error DistDir is required
#endif
#ifndef ReleaseTag
  #define ReleaseTag "v74.7"
#endif
#ifndef AppVersion
  #define AppVersion "74.7.0"
#endif
#ifndef BootstrapperPath
  #error BootstrapperPath is required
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
Compression=lzma2/max
SolidCompression=yes
LZMAUseSeparateProcess=yes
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
Source: "{#PayloadDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs; Excludes: "__pycache__\*,*.pyc,*.pyo,*.lock,added_devices.json,tray_config.json,update_state.json,battery_activity.json,battery_usage.json,low_battery_alert.json,tray_pid.txt,open-update.request"
; The new standalone helper also closes older Python/WebView installations.
Source: "{#PayloadDir}\installer_helper.py"; Flags: dontcopy
; This small, Microsoft-signed bootstrapper downloads the shared runtime only if absent.
Source: "{#BootstrapperPath}"; DestName: "MicrosoftEdgeWebview2Setup.exe"; Flags: dontcopy

[Icons]
Name: "{group}\Nexus 外设电量中心"; Filename: "{app}\runtime\pythonw.exe"; Parameters: """{app}\my_devices.pyw"""; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"
Name: "{group}\Nexus 快速打开"; Filename: "{app}\runtime\pythonw.exe"; Parameters: """{app}\my_devices.pyw"" --keep-warm"; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"
Name: "{group}\Nexus 电量托盘"; Filename: "{app}\runtime\pythonw.exe"; Parameters: """{app}\tray_app.py"""; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"
Name: "{group}\检查 Nexus 更新"; Filename: "{app}\runtime\pythonw.exe"; Parameters: """{app}\my_devices.pyw"" --check-updates"; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"
Name: "{group}\卸载 Nexus"; Filename: "{uninstallexe}"
Name: "{autodesktop}\Nexus 外设电量中心"; Filename: "{app}\runtime\pythonw.exe"; Parameters: """{app}\my_devices.pyw"""; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"; Tasks: desktopicon
Name: "{autodesktop}\Nexus 电量托盘"; Filename: "{app}\runtime\pythonw.exe"; Parameters: """{app}\tray_app.py"""; WorkingDir: "{app}"; IconFilename: "{app}\assets\nexus.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\runtime\pythonw.exe"; Parameters: """{app}\my_devices.pyw"""; WorkingDir: "{app}"; Description: "打开 Nexus 外设电量中心"; Flags: nowait postinstall skipifsilent
Filename: "{app}\runtime\pythonw.exe"; Parameters: """{app}\tray_app.py"""; WorkingDir: "{app}"; Description: "启动电量托盘"; Flags: nowait postinstall skipifsilent

[UninstallRun]
Filename: "{app}\runtime\python.exe"; Parameters: "-B ""{app}\installer_helper.py"" --base-dir ""{app}"" --uninstall"; WorkingDir: "{app}"; Flags: runhidden waituntilterminated skipifdoesntexist; RunOnceId: "NexusFullShutdown"

[Code]
#include "WebViewPrerequisite.iss"

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  GoPath, PythonPath, HelperPath: String;
  VersionBefore: AnsiString;
  ExitCode: Integer;
begin
  Result := EnsureEvergreenWebView2;
  if Result <> '' then
    Exit;
  PythonPath := ExpandConstant('{app}\runtime\python.exe');
  if FileExists(PythonPath) then
  begin
    ExtractTemporaryFile('installer_helper.py');
    HelperPath := ExpandConstant('{tmp}\installer_helper.py');
    if (not Exec(PythonPath, '-B "' + HelperPath + '" --base-dir "' + ExpandConstant('{app}') + '"', ExpandConstant('{app}'), SW_HIDE, ewWaitUntilTerminated, ExitCode)) or (ExitCode <> 0) then
      Result := '请先退出此安装目录的 Nexus 主窗口和托盘，再重新安装。';
    Exit;
  end;
  // v74.1-v74.5 used the Go desktop backend without a Python runtime.
  // The RPC-only Go backend in v74.6 must never receive desktop CLI commands.
  GoPath := ExpandConstant('{app}\native\NexusBackend.exe');
  if FileExists(GoPath) then
  begin
    if not LoadStringFromFile(ExpandConstant('{app}\VERSION'), VersionBefore) then
    begin
      Result := '无法识别已有 Nexus 版本，请先退出旧程序并修复原安装目录。';
      Exit;
    end;
    if (Trim(VersionBefore) <> 'v74.1') and (Trim(VersionBefore) <> 'v74.2') and
       (Trim(VersionBefore) <> 'v74.3') and (Trim(VersionBefore) <> 'v74.4') and
       (Trim(VersionBefore) <> 'v74.5') then
    begin
      Result := '已有 Nexus 安装缺少 Python 运行环境，请先修复或退出旧程序后重新安装。';
      Exit;
    end;
    if (not Exec(GoPath, '--shutdown', ExpandConstant('{app}'), SW_HIDE, ewWaitUntilTerminated, ExitCode)) or (ExitCode <> 0) then
      Result := '请先退出旧版 Nexus 主窗口和托盘，再重新安装。';
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  PythonPath, CleanupError: String;
  ExitCode: Integer;
begin
  if CurStep <> ssPostInstall then
    Exit;
  PythonPath := ExpandConstant('{app}\runtime\python.exe');
  if (not Exec(PythonPath, '-B "' + ExpandConstant('{app}\migrate_install.py') + '"', ExpandConstant('{app}'), SW_HIDE, ewWaitUntilTerminated, ExitCode)) or (ExitCode <> 0) then
    RaiseException('Nexus 无法更新原有快捷方式，请重新运行安装包。');
  CleanupError := CleanupLegacyWebView2;
  if CleanupError <> '' then
    RaiseException(CleanupError);
end;
