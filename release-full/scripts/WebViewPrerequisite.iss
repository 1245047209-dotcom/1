// Shared by the production installer and its in-memory test harness.
const
  WebView2ClientKey = 'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}';

function ValidWebView2Version(const Value: String): Boolean;
var
  Version: Int64;
begin
  if not StrToVersion(Trim(Value), Version) then
  begin
    Result := False;
    Exit;
  end;
  Result := Version <> 0;
end;

function ReadWebView2Version(const Root: Integer; var Version: String): Boolean;
begin
#ifdef WebViewPrerequisiteTests
  Result := MockReadWebView2Version(Root, Version);
#else
  Result := RegQueryStringValue(Root, WebView2ClientKey, 'pv', Version);
#endif
end;

function HasWebView2AtRoot(const Root: Integer): Boolean;
var
  Version: String;
begin
  Result := ReadWebView2Version(Root, Version) and ValidWebView2Version(Version);
end;

function HasEvergreenWebView2: Boolean;
begin
  // Microsoft documents HKLM's 32-bit EdgeUpdate view and the current-user key.
  // Fixed Version runtimes do not register these keys and are not counted here.
  Result := HasWebView2AtRoot(HKLM32) or HasWebView2AtRoot(HKCU32);
  if (not Result) and IsWin64 then
    Result := HasWebView2AtRoot(HKCU64);
end;

function RunWebView2Bootstrapper(var ExitCode: Integer): Boolean;
var
  Bootstrapper: String;
begin
#ifdef WebViewPrerequisiteTests
  Result := MockRunWebView2Bootstrapper(ExitCode);
#else
  ExtractTemporaryFile('MicrosoftEdgeWebview2Setup.exe');
  Bootstrapper := ExpandConstant('{tmp}\MicrosoftEdgeWebview2Setup.exe');
  Result := Exec(Bootstrapper, '/silent /install', '', SW_HIDE, ewWaitUntilTerminated, ExitCode);
#endif
end;

procedure WaitForWebView2Registration;
begin
#ifndef WebViewPrerequisiteTests
  Sleep(500);
#endif
end;

function EnsureEvergreenWebView2: String;
var
  ExitCode, Attempt: Integer;
begin
  Result := '';
  if HasEvergreenWebView2 then
  begin
    Log('Using the installed shared WebView2 Runtime; no runtime download needed.');
    Exit;
  end;
  // Run before stopping or changing the existing Nexus installation. An offline
  // or failed runtime download must leave the old application and fixed runtime intact.
  Log('Shared WebView2 Runtime missing; running Microsoft bootstrapper.');
  if not RunWebView2Bootstrapper(ExitCode) then
  begin
    Result := '无法启动 Microsoft WebView2 运行环境安装程序。请重新下载安装包后重试。';
    Exit;
  end;
  Log(Format('Microsoft WebView2 bootstrapper exited with code %d.', [ExitCode]));
  // The installed registration is authoritative, even when another Edge
  // updater completed the runtime installation during this attempt.
  for Attempt := 1 to 20 do
  begin
    if HasEvergreenWebView2 then
      Exit;
    WaitForWebView2Registration;
  end;
  Result := 'Microsoft WebView2 运行环境未能安装。请连接网络后重试，或先从微软官网安装 WebView2 Runtime。原有 Nexus 文件和设备数据尚未修改。';
end;

function LegacyWebView2Exists: Boolean;
begin
#ifdef WebViewPrerequisiteTests
  Result := MockLegacyRuntimeExists;
#else
  Result := DirExists(ExpandConstant('{app}\runtime\WebView2'));
#endif
end;

function RemoveLegacyWebView2: Boolean;
begin
#ifdef WebViewPrerequisiteTests
  Result := MockRemoveLegacyRuntime;
#else
  // Exact application-owned path shipped by v74.6, never a system browser
  // directory or the separate profile in LocalAppData/NexusBatteryCenter.
  Result := DelTree(ExpandConstant('{app}\runtime\WebView2'), True, True, True);
#endif
end;

function CleanupLegacyWebView2: String;
begin
  Result := '';
  if not HasEvergreenWebView2 then
  begin
    Result := '共享 WebView2 运行环境已不可用。请连接网络后重新运行安装包；旧版内置运行环境尚未删除。';
    Exit;
  end;
  if LegacyWebView2Exists then
    if not RemoveLegacyWebView2 then
      Result := 'Nexus 已安装，但旧版内置 WebView2 文件仍被占用。请退出此安装目录的 Nexus 后重新运行安装包，以完成空间清理。';
end;
