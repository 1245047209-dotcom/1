#ifndef DistDir
  #error DistDir is required
#endif
#ifndef RepoAssetURL
  #error RepoAssetURL is required
#endif

[Setup]
AppId=NexusOnlineSetup
AppName=Nexus 外设电量中心
AppVersion={#AppVersion}
AppVerName=Nexus 外设电量中心 {#ReleaseTag}
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
CreateAppDir=no
Uninstallable=no
CloseApplications=no
RestartApplications=no
DisableFinishedPage=yes
WizardStyle=modern
OutputDir={#DistDir}
OutputBaseFilename=Nexus-{#ReleaseTag}-Windows-x64-Setup

[Code]
#include "bootstrap-parts.iss"

var
  DownloadPage: TDownloadWizardPage;

procedure InitializeWizard;
begin
  DownloadPage := CreateDownloadPage('正在下载 Nexus', '正在逐段下载并校验完整安装包。', nil);
  DownloadPage.ShowBaseNameInsteadOfUrl := True;
end;

procedure DownloadPart(const Name, Hash: String; const ExpectedSize: Integer);
var
  Attempt, ActualSize: Integer;
  PartPath, URL: String;
begin
  PartPath := ExpandConstant('{tmp}\') + Name;
  for Attempt := 1 to 8 do
  begin
    DownloadPage.Clear;
    URL := '{#RepoAssetURL}' + Name;
    if Attempt > 1 then
      URL := URL + '?nexus-retry=' + IntToStr(Attempt);
    DownloadPage.Add(URL, Name, Hash);
    try
      DownloadPage.Download;
      if not FileSize(PartPath, ActualSize) or (ActualSize <> ExpectedSize) then
        RaiseException('下载分段大小不符：' + Name);
      Exit;
    except
      if DownloadPage.AbortedByUser or (Attempt = 8) then
        RaiseException(GetExceptionMessage);
      Log('Retrying ' + Name + ': ' + GetExceptionMessage);
      DeleteFile(PartPath);
      Sleep(500 * Attempt);
    end;
  end;
end;

procedure FetchInstaller(const InstallerPath: String);
var
  Index, Size, ActualSize: Integer;
  Name, Hash: String;
  Joined, Part: TFileStream;
begin
  DownloadPage.Show;
  try
    Joined := TFileStream.Create(InstallerPath, fmCreate);
    try
      for Index := 1 to PartCount do
      begin
        GetPart(Index, Name, Hash, Size);
        DownloadPart(Name, Hash, Size);
        Part := TFileStream.Create(ExpandConstant('{tmp}\') + Name, fmOpenRead or fmShareDenyWrite);
        try
          if Joined.CopyFrom(Part, Size, 65536) <> Size then
            RaiseException('无法读取安装包分段：' + Name);
        finally
          Part.Free;
        end;
        DeleteFile(ExpandConstant('{tmp}\') + Name);
      end;
    finally
      Joined.Free;
    end;
  finally
    DownloadPage.Hide;
  end;

  if not FileSize(InstallerPath, ActualSize) or (ActualSize <> InstallerSize) or
     (CompareText(GetSHA256OfFile(InstallerPath), InstallerSHA256) <> 0) then
    RaiseException('完整安装包校验失败。');
end;

function InstallerArguments: String;
var
  I: Integer;
  Arg, SwitchName: String;
begin
  Result := '/SP- /NORESTART';
  for I := 1 to ParamCount do
  begin
    Arg := ParamStr(I);
    SwitchName := UpperCase(Arg);
    if Copy(SwitchName, 1, 5) = '/DIR=' then
      Result := Result + ' /DIR=' + AddQuotes(Copy(Arg, 6, Length(Arg)))
    else if Copy(SwitchName, 1, 7) = '/TASKS=' then
      Result := Result + ' /TASKS=' + AddQuotes(Copy(Arg, 8, Length(Arg)))
    else if (SwitchName = '/SILENT') or (SwitchName = '/VERYSILENT') or
            (SwitchName = '/SUPPRESSMSGBOXES') or (SwitchName = '/NOICONS') then
      Result := Result + ' ' + SwitchName;
  end;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  InstallerPath: String;
  ExitCode: Integer;
begin
  Result := '';
  InstallerPath := ExpandConstant('{tmp}\') + InstallerName;
  try
    FetchInstaller(InstallerPath);
    if not Exec(InstallerPath, InstallerArguments, ExpandConstant('{tmp}'),
                SW_SHOWNORMAL, ewWaitUntilTerminated, ExitCode) then
      RaiseException('无法启动已校验的安装程序。');
    if ExitCode <> 0 then
      RaiseException('安装程序退出，代码 ' + IntToStr(ExitCode) + '。');
  except
    Result := 'Nexus 更新未完成：' + GetExceptionMessage;
  end;
end;
