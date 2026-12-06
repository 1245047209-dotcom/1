$ErrorActionPreference = 'Stop'
$repo = Split-Path (Split-Path $PSScriptRoot -Parent) -Parent
$meta = Get-Content (Join-Path (Split-Path $PSScriptRoot -Parent) 'release-full.json') -Raw | ConvertFrom-Json
$build = Join-Path $env:RUNNER_TEMP 'nexus-full-v74.6'
$install = Join-Path $build 'public download upgrade'
$args = @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/SP-','/NOICONS','/TASKS=""',('/DIR="'+$install+'"'))
$old = Start-Process -FilePath (Join-Path $build 'v73.9.exe') -ArgumentList $args -WindowStyle Hidden -PassThru -Wait
if ($old.ExitCode -ne 0) { throw 'Public fixture baseline installation failed' }
$env:PYTHONPATH = Join-Path $repo 'sources/v74.6'
python (Join-Path $PSScriptRoot 'verify_full_release.py') seed $install
if ($LASTEXITCODE -ne 0) { throw 'Seed failed' }
@'
import json,sys
sys.path.insert(0,sys.argv[1])
import update_client as updater
assert updater.current_version()=='v73.9'
metadata=json.loads(updater._read_small('https://api.github.com/repos/1245047209-dotcom/1/releases/tags/v74.6'))
assert metadata['prerelease'] and not metadata['draft']
metadata['prerelease']=False
release=updater.parse_release(metadata,updater.DEFAULT_REPOSITORY,'v73.9')
path,checksum=updater.download_installer(release,directory=sys.argv[2])
assert path.stat().st_size==release.size
print('Old installed updater downloaded and verified full public installer:',path,checksum)
'@ | & (Join-Path $install 'runtime/python.exe') -B - $install (Join-Path $build 'public-download')
if ($LASTEXITCODE -ne 0) { throw 'Old updater public download/hash verification failed' }
$setup = Start-Process -FilePath (Join-Path $build ('public-download/'+$meta.installer)) -ArgumentList $args -WindowStyle Hidden -PassThru -Wait
if ($setup.ExitCode -ne 0) { throw 'Public installer upgrade failed' }
python (Join-Path $PSScriptRoot 'verify_full_release.py') verify $install
if ($LASTEXITCODE -ne 0) { throw 'Public installer data/manifest verification failed' }
& (Join-Path $install 'runtime/python.exe') -B (Join-Path $PSScriptRoot 'smoke_full_release.py') $install
if ($LASTEXITCODE -ne 0) { throw 'Public installer runtime smoke failed' }
