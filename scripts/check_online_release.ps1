$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$meta = Get-Content -LiteralPath (Join-Path $root 'release-input/release.json') -Raw -Encoding UTF8 | ConvertFrom-Json
if (-not $meta.offline_installer) { exit 0 }

$buildRoot = Join-Path $env:RUNNER_TEMP ('nexus-build-' + $meta.tag)
$baseline = Join-Path $buildRoot 'online upgrade baseline'
$fixture = Join-Path $buildRoot 'online-download'
$arguments = @('/SP-', '/NORESTART', '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NOICONS', '/TASKS=""', ('/DIR="'+$baseline+'"'))
$old = Start-Process -FilePath (Join-Path $buildRoot 'base-setup.exe') -ArgumentList $arguments -WindowStyle Hidden -PassThru -Wait
if ($old.ExitCode -ne 0) { throw "Baseline setup failed: $($old.ExitCode)" }

$state = Join-Path $baseline 'update_state.json'
$sentinel = '{"auto_check":false}'
[IO.File]::WriteAllText($state, $sentinel)

@'
import json
import sys
sys.path.insert(0, sys.argv[1])
import update_client as updater

tag, target, installed = sys.argv[2:]
assert updater.current_version() == installed
repository = updater.DEFAULT_REPOSITORY
candidate = json.loads(updater._read_small(f"https://api.github.com/repos/{repository}/releases/tags/{tag}"))
assert candidate["tag_name"] == tag and candidate["prerelease"] and not candidate["draft"]
candidate["prerelease"] = False
update = updater.parse_release(candidate, repository, installed)
installer, sha256 = updater.download_installer(update, directory=target)
print(f"v73.9 accepted {installer.name}, {installer.stat().st_size} bytes, SHA256 {sha256}")
'@ | & (Join-Path $baseline 'runtime/python.exe') -B - $baseline $meta.tag $fixture $meta.base_installer.tag
if ($LASTEXITCODE -ne 0) { throw 'v73.9 could not download and verify the public online setup' }

$log = Join-Path $buildRoot 'online-setup.log'
$online = Start-Process -FilePath (Join-Path $fixture $meta.installer) -ArgumentList ($arguments + ('/LOG="'+$log+'"')) -WindowStyle Hidden -PassThru -Wait
if ($online.ExitCode -ne 0) {
    if (Test-Path -LiteralPath $log) { Get-Content -LiteralPath $log -Tail 60 }
    throw "Online setup failed: $($online.ExitCode)"
}
if ([IO.File]::ReadAllText($state) -ne $sentinel) { throw 'Online upgrade replaced the update settings' }
python (Join-Path $PSScriptRoot 'check_release.py') $baseline
if ($LASTEXITCODE -ne 0) { throw 'Online upgrade manifest verification failed' }
Write-Output "Verified the public online setup on $($meta.base_installer.tag) with a path containing spaces."
