// Runs only in-memory prerequisite tests. InitializeSetup always returns False,
// so no files are installed, no registry keys are changed and no app is closed.
#define WebViewPrerequisiteTests
#ifndef ProbeOutputDir
  #define ProbeOutputDir "."
#endif
[Setup]
AppId=NexusWebViewPrerequisiteProbe
AppName=Nexus WebView Prerequisite Probe
AppVersion=1
DefaultDirName={tmp}\NexusWebViewPrerequisiteProbe
CreateAppDir=no
Uninstallable=no
PrivilegesRequired=lowest
OutputDir={#ProbeOutputDir}
OutputBaseFilename=Nexus-WebViewPrerequisite-Probe
Compression=none

[Code]
var
  MockMachine32, MockUser32, MockUser64: String;
  MockLaunchSuccess, MockPublishesRuntime, MockLegacyExists, MockDeleteSuccess: Boolean;
  MockBootstrapCalls, MockDeleteCalls, Assertions: Integer;

function MockReadWebView2Version(const Root: Integer; var Version: String): Boolean;
begin
  Version := '';
  if Root = HKLM32 then Version := MockMachine32;
  if Root = HKCU32 then Version := MockUser32;
  if Root = HKCU64 then Version := MockUser64;
  Result := Version <> '';
end;

function MockRunWebView2Bootstrapper(var ExitCode: Integer): Boolean;
begin
  MockBootstrapCalls := MockBootstrapCalls + 1;
  Result := MockLaunchSuccess;
  ExitCode := 1;
  if Result and MockPublishesRuntime then
  begin
    MockUser32 := '157.0.0.0';
    ExitCode := 0;
  end;
end;

function MockLegacyRuntimeExists: Boolean;
begin
  Result := MockLegacyExists;
end;

function MockRemoveLegacyRuntime: Boolean;
begin
  MockDeleteCalls := MockDeleteCalls + 1;
  Result := MockDeleteSuccess;
  if Result then MockLegacyExists := False;
end;

#include "WebViewPrerequisite.iss"

procedure ResetMocks;
begin
  MockMachine32 := '';
  MockUser32 := '';
  MockUser64 := '';
  MockLaunchSuccess := False;
  MockPublishesRuntime := False;
  MockLegacyExists := True;
  MockDeleteSuccess := True;
  MockBootstrapCalls := 0;
  MockDeleteCalls := 0;
end;

procedure Check(const Value: Boolean; const Message: String);
begin
  Assertions := Assertions + 1;
  if not Value then RaiseException('Prerequisite probe failed: ' + Message);
end;

procedure RunPrerequisiteTests;
begin
  Check(not ValidWebView2Version(''), 'empty version');
  Check(not ValidWebView2Version('0.0.0.0'), 'zero version');
  Check(not ValidWebView2Version('not-a-version'), 'malformed version');
  Check(ValidWebView2Version('137.0.3296.83'), 'valid runtime older than SDK major');

  ResetMocks;
  Check(not HasEvergreenWebView2, 'missing registry keys do not count fixed runtime');
  MockMachine32 := '0.0.0.0';
  Check(not HasEvergreenWebView2, 'zero machine registration is missing');
  MockMachine32 := '137.0.3296.83';
  Check(HasEvergreenWebView2, 'HKLM32 / WOW6432Node runtime');
  Check(EnsureEvergreenWebView2 = '', 'already installed runtime');
  Check(MockBootstrapCalls = 0, 'already installed skips bootstrap and download');

  ResetMocks;
  MockUser32 := '137.0.3296.83';
  Check(HasEvergreenWebView2, 'HKCU runtime');
  Check(EnsureEvergreenWebView2 = '', 'per-user runtime accepted');
  Check(MockBootstrapCalls = 0, 'per-user runtime skips bootstrap and download');

  if IsWin64 then
  begin
    ResetMocks;
    MockUser64 := '137.0.3296.83';
    Check(HasEvergreenWebView2, '64-bit current-user view');
  end;

  ResetMocks;
  Check(EnsureEvergreenWebView2 <> '', 'bootstrap launch failure aborts');
  Check(MockBootstrapCalls = 1, 'missing runtime invokes bootstrap once');
  Check(CleanupLegacyWebView2 <> '', 'missing runtime blocks fixed-runtime cleanup');
  Check(MockLegacyExists and (MockDeleteCalls = 0), 'launch failure preserves legacy fixed runtime');

  ResetMocks;
  MockLaunchSuccess := True;
  Check(EnsureEvergreenWebView2 <> '', 'network/installation failure aborts');
  Check(CleanupLegacyWebView2 <> '', 'failed install blocks cleanup');
  Check(MockLegacyExists and (MockDeleteCalls = 0), 'failed download preserves legacy fixed runtime');

  ResetMocks;
  MockLaunchSuccess := True;
  MockPublishesRuntime := True;
  Check(EnsureEvergreenWebView2 = '', 'bootstrap installs missing runtime');
  Check(MockBootstrapCalls = 1, 'successful bootstrap called once');
  Check(CleanupLegacyWebView2 = '', 'confirmed shared runtime permits cleanup');
  Check((not MockLegacyExists) and (MockDeleteCalls = 1), 'only successful setup removes legacy fixed runtime');

  ResetMocks;
  MockMachine32 := '137.0.3296.83';
  MockDeleteSuccess := False;
  Check(CleanupLegacyWebView2 <> '', 'cleanup failure prompts retry');
end;

function InitializeSetup: Boolean;
var
  ResultFile: String;
begin
  Result := False;
  Assertions := 0;
  RunPrerequisiteTests;
  ResultFile := ExpandConstant('{param:ResultFile|}');
  if ResultFile = '' then RaiseException('ResultFile parameter is required');
  if not SaveStringToFile(ResultFile, Format('PASS %d assertions', [Assertions]) + #13#10, False) then
    RaiseException('Cannot write prerequisite probe result');
end;
