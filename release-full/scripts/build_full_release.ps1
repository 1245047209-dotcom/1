$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = Split-Path $PSScriptRoot -Parent
$repo = Split-Path $root -Parent
$source = Join-Path $repo 'sources/v74.6'
$meta = Get-Content (Join-Path $root 'release-full.json') -Raw | ConvertFrom-Json
$build = Join-Path $env:RUNNER_TEMP 'nexus-full-v74.6'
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

$cab = Join-Path $build 'webview2.cab'
FetchVerified $meta.webview2 $cab
$expanded = Join-Path $build 'webview-expanded'
New-Item -ItemType Directory -Force -Path $expanded | Out-Null
& expand.exe '-F:*' $cab $expanded | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'WebView2 CAB extraction failed' }
$browser = @(Get-ChildItem $expanded -Filter msedgewebview2.exe -Recurse)
if ($browser.Count -ne 1) { throw 'Expected exactly one fixed WebView2 runtime' }
$signature = Get-AuthenticodeSignature $browser[0].FullName
if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch 'Microsoft Corporation') { throw 'WebView2 signature invalid' }
Copy-Item -LiteralPath $browser[0].Directory.FullName -Destination (Join-Path $runtime 'WebView2') -Recurse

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
RunChecked (Join-Path $compiler 'ISCC.exe') @(('/DPayloadDir='+$payload),('/DDistDir='+$dist),'/DReleaseTag=v74.6','/DAppVersion=74.6.0',(Join-Path $PSScriptRoot 'Nexus-full.iss'))
$installer = Join-Path $dist $meta.installer
if ((Get-Item $installer).Length -gt 536870912) { throw 'Installer exceeds updater limit' }
$hash = (Get-FileHash $installer -Algorithm SHA256).Hash.ToLowerInvariant()
[IO.File]::WriteAllText((Join-Path $dist 'Nexus-v74.6-SHA256.txt'),($hash+'  '+$meta.installer+"`n"))
Copy-Item (Join-Path $dist 'Nexus-v74.6-SHA256.txt') ($installer+'.sha256')

foreach ($previous in $meta.baselines) {
    $old = Join-Path $build ($previous.tag+'.exe')
    FetchVerified $previous $old
    $install = Join-Path $build ('upgrade from '+$previous.tag)
    $args = @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/SP-','/NOICONS','/TASKS=""',('/DIR="'+$install+'"'))
    RunSetup $old $args
    RunChecked python @((Join-Path $PSScriptRoot 'verify_full_release.py'),'seed',$install)
    RunSetup $installer ($args + ('/LOG="'+(Join-Path $build ('upgrade-'+$previous.tag+'.log'))+'"'))
    RunChecked python @((Join-Path $PSScriptRoot 'verify_full_release.py'),'verify',$install)
    RunChecked (Join-Path $install 'runtime/python.exe') @('-B',(Join-Path $PSScriptRoot 'smoke_full_release.py'),$install)
    # Reinstall the new architecture too, exercising its own shutdown/migration.
    if ($previous.tag -eq 'v74.5') {
        RunSetup $installer $args
        RunChecked python @((Join-Path $PSScriptRoot 'verify_full_release.py'),'verify',$install)
    }
}
Write-Output 'Full v74.6 installer built; old-version upgrades, runtime, WebView, data and startup verified.'
