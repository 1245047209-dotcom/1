$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$repoRoot = Split-Path $PSScriptRoot -Parent
$meta = Get-Content -LiteralPath (Join-Path $repoRoot 'release-input/release.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$buildRoot = Join-Path $env:RUNNER_TEMP ('nexus-build-' + $meta.tag)
New-Item -ItemType Directory -Path $buildRoot | Out-Null
$dist = Join-Path $repoRoot 'dist'
$payload = Join-Path $buildRoot 'payload'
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

New-Item -ItemType Directory -Path $dist | Out-Null
$numericVersion = $meta.tag.Substring(1)
while (($numericVersion.Split('.')).Count -lt 3) { $numericVersion += '.0' }
& (Join-Path $compiler 'ISCC.exe') ('/DPayloadDir='+$payload) ('/DDistDir='+$dist) ('/DReleaseTag='+$meta.tag) ('/DAppVersion='+$numericVersion) (Join-Path $PSScriptRoot 'Nexus.iss')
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
$shell = New-Object -ComObject WScript.Shell
$startupFolder = [Environment]::GetFolderPath('Startup', 'DoNotVerify')
New-Item -ItemType Directory -Path $startupFolder -Force | Out-Null
$startupName = '电量托盘.lnk'
$startupPath = Join-Path $startupFolder $startupName
$link = $shell.CreateShortcut($startupPath)
$link.TargetPath = Join-Path $baseline 'runtime/pythonw.exe'
$link.Arguments = '"' + (Join-Path $baseline 'tray_app.py') + '"'
$link.Save()
$approval = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder'
New-Item -Path $approval -Force | Out-Null
New-ItemProperty -LiteralPath $approval -Name $startupName -PropertyType Binary `
    -Value ([byte[]]@(3,0,0,0,0,0,0,0,0,0,0,0)) -Force | Out-Null

$installer = Join-Path $dist $meta.installer
RunSetup $installer @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/SP-','/NOICONS','/TASKS=""',('/DIR="'+$baseline+'"'),('/LOG="'+(Join-Path $buildRoot 'smoke-install.log')+'"'))
foreach ($name in $sentinels.Keys) {
    if ([IO.File]::ReadAllText((Join-Path $baseline $name)) -ne $sentinels[$name]) {
        throw "Upgrade replaced user data: $name"
    }
}
$migrated = $shell.CreateShortcut($startupPath)
$setting = Get-ItemPropertyValue -LiteralPath $approval -Name $startupName
python -c 'import os,sys; raise SystemExit(0 if os.path.samefile(sys.argv[1], sys.argv[2]) else 1)' $migrated.TargetPath (Join-Path $baseline 'native/NexusBackend.exe')
if ($LASTEXITCODE -ne 0 -or $migrated.Arguments -ne '--tray' -or $setting[0] -ne 3) {
    throw 'Upgrade did not preserve and retarget the disabled startup entry'
}
python (Join-Path $PSScriptRoot 'check_release.py') $baseline
if ($LASTEXITCODE -ne 0) { throw 'Installed payload verification failed' }
python (Join-Path $PSScriptRoot 'check_native_main.py') $baseline
if ($LASTEXITCODE -ne 0) { throw 'Installed Go main-window or tray smoke failed' }
python (Join-Path $PSScriptRoot 'finalize_release.py') $payload $dist
if ($LASTEXITCODE -ne 0) { throw 'Artifact/checksum preparation failed' }
Write-Output "Verified source, Go/WPF startup, and upgrade preservation for $($meta.tag)."
