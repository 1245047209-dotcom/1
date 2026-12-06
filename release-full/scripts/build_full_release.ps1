$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = Split-Path $PSScriptRoot -Parent
$repo = Split-Path $root -Parent
$source = Join-Path $repo 'sources/v74.7'
$meta = Get-Content (Join-Path $root 'release-full.json') -Raw | ConvertFrom-Json
$build = Join-Path $env:RUNNER_TEMP 'nexus-full-v74.7'
$payload = Join-Path $build 'payload'
$dist = Join-Path $repo 'dist'
$env:PYTHONPATH = $source
New-Item -ItemType Directory -Force -Path $build,$payload,$dist | Out-Null

function RunChecked([string]$exe, [string[]]$arguments) {
    & $exe @arguments
    if ($LASTEXITCODE -ne 0) { throw "$exe failed: $LASTEXITCODE" }
}
function FetchVerified($spec, [string]$target) {
    Invoke-WebRequest -Uri $spec.url -OutFile $target -MaximumRetryCount 3
    if ((Get-FileHash $target -Algorithm SHA256).Hash.ToLowerInvariant() -ne $spec.sha256) { throw "Hash mismatch: $target" }
}
function RunSetup([string]$exe, [string[]]$arguments) {
    $p = Start-Process -FilePath $exe -ArgumentList $arguments -WindowStyle Hidden -PassThru -Wait
    if ($p.ExitCode -ne 0) { throw "Setup failed $($p.ExitCode): $exe" }
}

# Validate and archive exact source bytes before doing expensive compilation.
RunChecked python @('-B',(Join-Path $PSScriptRoot 'check_installer_helpers.py'))
RunChecked python @((Join-Path $PSScriptRoot 'prepare_payload.py'),$source,'--source-zip',$dist)

Push-Location $source
try {
    RunChecked python @('-B','-m','unittest','discover','-s','tests')
    Push-Location go_backend
    try { RunChecked go @('test','-count=1','./...'); RunChecked go @('vet','./...') } finally { Pop-Location }
} finally { Pop-Location }
Copy-Item -Path (Join-Path $source '*') -Destination $payload -Recurse
# Runtime state and caches never enter the installer.
RunChecked python @((Join-Path $PSScriptRoot 'prepare_payload.py'),$payload)
$runtime = Join-Path $payload 'runtime'
New-Item -ItemType Directory -Force -Path $runtime | Out-Null
$pythonRoot = (& python -c 'import sys; print(sys.base_prefix)').Trim()
foreach ($dir in @('DLLs','Lib','tcl')) { Copy-Item -LiteralPath (Join-Path $pythonRoot $dir) -Destination $runtime -Recurse }
Get-ChildItem $pythonRoot -File | Where-Object { $_.Extension -in @('.exe','.dll','.txt') } | Copy-Item -Destination $runtime
RunChecked python @((Join-Path $PSScriptRoot 'prepare_payload.py'),$runtime,'--runtime')
RunChecked (Join-Path $runtime 'python.exe') @('-I','-B','-c','import tkinter,ssl,ctypes,sqlite3; root=tkinter.Tk(); root.withdraw(); root.destroy(); print("Bundled Python/Tk/SSL ready")')

# Reuse the maintained system runtime. This tiny Microsoft bootstrapper only
# downloads a runtime on machines where Evergreen WebView2 is missing.
$bootstrapper = Join-Path $build 'WebView2Bootstrapper.exe'
FetchVerified $meta.webview2_bootstrapper $bootstrapper
$signature = Get-AuthenticodeSignature $bootstrapper
if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch 'Microsoft Corporation') { throw 'WebView2 bootstrapper signature invalid' }
if ((Get-Item $bootstrapper).Length -gt 4MB) { throw 'Expected the small Evergreen bootstrapper, not a browser runtime' }

Push-Location (Join-Path $source 'web_frontend')
try {
    RunChecked npm.cmd @('ci','--no-audit','--no-fund')
    RunChecked npx.cmd @('tsc','--noEmit')
    RunChecked npm.cmd @('run','build','--','--outDir',(Join-Path $payload 'web_frontend/dist'))
} finally { Pop-Location }
Push-Location (Join-Path $source 'go_backend')
try { RunChecked go @('build','-trimpath','-ldflags','-s -w','-o',(Join-Path $payload 'native/NexusBackend.exe'),'.') } finally { Pop-Location }
& (Join-Path $source 'native/Build-Frontend.ps1') -OutputPath (Join-Path $payload 'native/NexusNative.exe') -AssetsPath (Join-Path $payload 'assets')
& (Join-Path $source 'native/Build-WebView.ps1') -OutputPath (Join-Path $payload 'native/NexusWebView.exe') -AssetsPath (Join-Path $payload 'assets')
RunChecked python @((Join-Path $PSScriptRoot 'prepare_payload.py'),$payload,'--manifest')

$compilerSetup = Join-Path $build 'inno-setup.exe'
FetchVerified $meta.compiler $compilerSetup
$compiler = Join-Path $build 'compiler'
RunSetup $compilerSetup @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/SP-','/CURRENTUSER','/NOICONS','/TASKS=""',('/DIR="'+$compiler+'"'))
RunChecked (Join-Path $compiler 'ISCC.exe') @(('/DProbeOutputDir='+$build),(Join-Path $PSScriptRoot 'Test-WebViewPrerequisite.iss'))
$probeResult = Join-Path $build 'webview-prerequisite-probe.txt'
if (Test-Path -LiteralPath $probeResult) { Remove-Item -LiteralPath $probeResult }
$probe = Start-Process -FilePath (Join-Path $build 'Nexus-WebViewPrerequisite-Probe.exe') -ArgumentList @('/VERYSILENT','/SUPPRESSMSGBOXES','/SP-',('/ResultFile="'+$probeResult+'"')) -WindowStyle Hidden -PassThru -Wait
if (-not (Test-Path -LiteralPath $probeResult) -or [IO.File]::ReadAllText($probeResult) -notmatch '^PASS ') { throw 'WebView2 prerequisite branch probe failed' }
Get-Content -LiteralPath $probeResult
RunChecked (Join-Path $compiler 'ISCC.exe') @(('/DPayloadDir='+$payload),('/DDistDir='+$dist),('/DBootstrapperPath='+$bootstrapper),'/DReleaseTag=v74.7','/DAppVersion=74.7.0',(Join-Path $PSScriptRoot 'Nexus-full.iss'))
$installer = Join-Path $dist $meta.installer
if ((Get-Item $installer).Length -gt $meta.installer_max_bytes) { throw "Installer exceeds compact package limit of $($meta.installer_max_bytes) bytes" }
Write-Output "Complete application installer size: $((Get-Item $installer).Length) bytes; no private browser runtime bundled."
$hash = (Get-FileHash $installer -Algorithm SHA256).Hash.ToLowerInvariant()
[IO.File]::WriteAllText((Join-Path $dist 'Nexus-v74.7-SHA256.txt'),($hash+'  '+$meta.installer+"`n"))
Copy-Item (Join-Path $dist 'Nexus-v74.7-SHA256.txt') ($installer+'.sha256')

foreach ($previous in $meta.baselines) {
    $old = Join-Path $build ($previous.tag+'.exe')
    FetchVerified $previous $old
    $install = Join-Path $build ('upgrade from '+$previous.tag)
    $installArgs = @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/SP-','/NOICONS','/TASKS=""',('/DIR="'+$install+'"'))
    RunSetup $old $installArgs
    if ($previous.tag -eq 'v74.6' -and -not (Test-Path -LiteralPath (Join-Path $install 'runtime/WebView2/msedgewebview2.exe'))) { throw 'The v74.6 baseline must contain its private browser for the cleanup test' }
    RunChecked python @((Join-Path $PSScriptRoot 'verify_full_release.py'),'seed',$install)
    RunSetup $installer ($installArgs + ('/LOG="'+(Join-Path $build ('upgrade-'+$previous.tag+'.log'))+'"'))
    RunChecked python @((Join-Path $PSScriptRoot 'verify_full_release.py'),'verify',$install)
    RunChecked (Join-Path $install 'runtime/python.exe') @('-B',(Join-Path $PSScriptRoot 'smoke_full_release.py'),$install)
    # Reinstall the new architecture too, exercising its own shutdown/migration.
    if ($previous.tag -eq 'v74.6') {
        RunSetup $installer $installArgs
        RunChecked python @((Join-Path $PSScriptRoot 'verify_full_release.py'),'verify',$install)
    }
}
Write-Output 'Compact v74.7 installer built; system WebView2, three old-version upgrades, private browser cleanup, data and startup verified.'
