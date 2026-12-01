$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$repoRoot = Split-Path $PSScriptRoot -Parent
$meta = Get-Content -LiteralPath (Join-Path $repoRoot 'release-input/release.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$buildRoot = Join-Path $env:RUNNER_TEMP ('nexus-build-' + $meta.tag)
New-Item -ItemType Directory -Path $buildRoot | Out-Null
$dist = Join-Path $repoRoot 'dist'
$payload = Join-Path $buildRoot 'payload'
$installerPayload = Join-Path $buildRoot 'installer-payload'
$baseline = Join-Path $buildRoot 'baseline'
$compiler = Join-Path $buildRoot 'compiler'

function FetchVerified($spec, [string]$target) {
    Invoke-WebRequest -Uri $spec.url -OutFile $target -MaximumRetryCount 3
    if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash.ToLowerInvariant() -ne $spec.sha256) {
        throw "Downloaded file failed SHA-256 verification: $target"
    }
}
function RunSetup([string]$file, [string[]]$setupArguments) {
    $process = Start-Process -FilePath $file -ArgumentList $setupArguments -WindowStyle Hidden -PassThru -Wait
    if ($process.ExitCode -ne 0) { throw "Setup failed with exit code $($process.ExitCode): $file" }
}

$baseSetup = Join-Path $buildRoot 'base-setup.exe'
$compilerSetup = Join-Path $buildRoot 'compiler-setup.exe'
FetchVerified $meta.base_installer $baseSetup
FetchVerified $meta.compiler $compilerSetup
RunSetup $baseSetup @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/SP-','/NOICONS',('/DIR="'+$baseline+'"'),('/LOG="'+(Join-Path $buildRoot 'baseline.log')+'"'))
RunSetup $compilerSetup @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/SP-','/CURRENTUSER','/NOICONS','/TASKS=""',('/DIR="'+$compiler+'"'),('/LOG="'+(Join-Path $buildRoot 'compiler.log')+'"'))

$frontend = Join-Path $buildRoot 'NexusNative.exe'
$backend = Join-Path $buildRoot 'NexusBackend.exe'
& (Join-Path $repoRoot 'app/native/Build-Frontend.ps1') -OutputPath $frontend -AssetsPath (Join-Path $baseline 'assets')
Push-Location -LiteralPath (Join-Path $repoRoot 'app/go_backend')
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    go test -count=1 -timeout 60s ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go regression tests failed' }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go vet failed' }
    go build -trimpath -ldflags '-s -w -H windowsgui' -o $backend ./cmd/nexus
    if ($LASTEXITCODE -ne 0) { throw 'Go backend compilation failed' }
} finally {
    Pop-Location
}
python (Join-Path $PSScriptRoot 'stage_payload.py') $repoRoot $baseline $payload $frontend $backend
if ($LASTEXITCODE -ne 0) { throw 'Payload staging failed' }

# Keep the original artwork in the source archive and optimize only the installer copy.
Copy-Item -LiteralPath $payload -Destination $installerPayload -Recurse
& (Join-Path $PSScriptRoot 'optimize_installer_artwork.ps1') -PayloadPath $installerPayload

New-Item -ItemType Directory -Path $dist | Out-Null
$numericVersion = $meta.tag.Substring(1)
while (($numericVersion.Split('.')).Count -lt 3) { $numericVersion += '.0' }
$fullInstallerDir = Join-Path $buildRoot 'full-installer'
New-Item -ItemType Directory -Path $fullInstallerDir | Out-Null
& (Join-Path $compiler 'ISCC.exe') ('/DPayloadDir='+$installerPayload) ('/DDistDir='+$fullInstallerDir) ('/DReleaseTag='+$meta.tag) ('/DAppVersion='+$numericVersion) (Join-Path $PSScriptRoot 'Nexus.iss')
if ($LASTEXITCODE -ne 0) { throw 'Installer compilation failed' }

# Exercise an actual upgrade in the disposable runner.
$sentinels = @{
    'added_devices.json' = '{"version":1,"selected":"aula-f87-default","view":"all","devices":[]}'
    'tray_config.json' = '{"interval":120,"autostart":false,"low_battery_alert":false}'
    'battery_activity.json' = '{"release_smoke_sentinel":true}'
    'battery_usage.json' = '{"release_smoke_sentinel":true}'
    'update_state.json' = '{"auto_check":false}'
    'low_battery_alert.json' = '{"version":1,"notified":true}'
}
foreach ($name in $sentinels.Keys) { [IO.File]::WriteAllText((Join-Path $baseline $name),$sentinels[$name]) }
function TestStartupLink([string]$step) {
    $env:NEXUS_RELEASE_UPGRADE_BASE = $baseline
    $env:NEXUS_RELEASE_UPGRADE_STEP = $step
    $env:NEXUS_RELEASE_UPGRADE_EXPECTED = if ($step -eq 'create') { $meta.base_installer.tag } else { $meta.tag }
    Push-Location -LiteralPath (Join-Path $repoRoot 'app/go_backend')
    try {
        go test -count=1 -v -run '^TestReleaseStartupLinkFixture$' ./internal/tray
        if ($LASTEXITCODE -ne 0) { throw "Startup migration fixture failed at $step" }
    } finally {
        Pop-Location
        Remove-Item Env:NEXUS_RELEASE_UPGRADE_BASE,Env:NEXUS_RELEASE_UPGRADE_STEP,Env:NEXUS_RELEASE_UPGRADE_EXPECTED
    }
}
New-Item -ItemType Directory -Path ([Environment]::GetFolderPath('Startup', 'DoNotVerify')) -Force | Out-Null
TestStartupLink 'create'
$approval = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder'
New-Item -Path $approval -Force | Out-Null
New-ItemProperty -LiteralPath $approval -Name '电量托盘.lnk' -PropertyType Binary `
    -Value ([byte[]]@(3,0,0,0,0,0,0,0,0,0,0,0)) -Force | Out-Null

$installer = Join-Path $fullInstallerDir $meta.installer
$installerSize = (Get-Item -LiteralPath $installer).Length
if ($meta.installer_max_bytes -and $installerSize -gt $meta.installer_max_bytes) {
    throw "Installer size $installerSize exceeds the release download limit of $($meta.installer_max_bytes) bytes"
}
RunSetup $installer @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/SP-','/NOICONS','/TASKS=""',('/DIR="'+$baseline+'"'),('/LOG="'+(Join-Path $buildRoot 'smoke-install.log')+'"'))
foreach ($name in $sentinels.Keys) {
    if ([IO.File]::ReadAllText((Join-Path $baseline $name)) -ne $sentinels[$name]) {
        throw "Upgrade replaced user data: $name"
    }
}
TestStartupLink 'verify'
python (Join-Path $PSScriptRoot 'check_release.py') $baseline
if ($LASTEXITCODE -ne 0) { throw 'Installed payload verification failed' }
python (Join-Path $PSScriptRoot 'check_native_main.py') $baseline
if ($LASTEXITCODE -ne 0) { throw 'Installed Go main-window or tray smoke failed' }
if ($meta.offline_installer) {
    $offlineInstaller = Join-Path $dist $meta.offline_installer
    Move-Item -LiteralPath $installer -Destination $offlineInstaller
    $bootstrapScript = Join-Path $buildRoot 'Nexus-bootstrap.iss'
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Nexus-bootstrap.iss') -Destination $bootstrapScript
    python (Join-Path $PSScriptRoot 'split_installer.py') $offlineInstaller (Join-Path $buildRoot 'bootstrap-parts.iss') $meta.tag
    if ($LASTEXITCODE -ne 0) { throw 'Installer split failed' }
    $assetUrl = "https://github.com/$env:GITHUB_REPOSITORY/releases/download/$($meta.tag)/"
    & (Join-Path $compiler 'ISCC.exe') ('/DDistDir='+$dist) ('/DReleaseTag='+$meta.tag) ('/DAppVersion='+$numericVersion) ('/DRepoAssetURL='+$assetUrl) $bootstrapScript
    if ($LASTEXITCODE -ne 0) { throw 'Online setup compilation failed' }
    if ((Get-Item -LiteralPath (Join-Path $dist $meta.installer)).Length -gt 3000000) { throw 'Online setup exceeds 3 MB' }
} else {
    Move-Item -LiteralPath $installer -Destination (Join-Path $dist $meta.installer)
}
python (Join-Path $PSScriptRoot 'finalize_release.py') $payload $dist
if ($LASTEXITCODE -ne 0) { throw 'Artifact/checksum preparation failed' }
Write-Output "Verified source, Go/WPF startup, and upgrade preservation for $($meta.tag)."
