$ErrorActionPreference = 'Stop'
$modulePath = Join-Path $PSScriptRoot 'go_backend'
$output = Join-Path $PSScriptRoot 'native/NexusBackend.exe'
$temporary = Join-Path $PSScriptRoot ('native/NexusBackend-' + [Guid]::NewGuid().ToString('N') + '.tmp.exe')

Push-Location -LiteralPath $modulePath
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    & go build -trimpath -ldflags '-s -w -H windowsgui' -o $temporary ./cmd/nexus
    if ($LASTEXITCODE -ne 0) { throw 'Go backend compilation failed.' }
    if (Test-Path -LiteralPath $output) { [IO.File]::Replace($temporary, $output, [NullString]::Value) }
    else { [IO.File]::Move($temporary, $output) }
    Write-Output $output
} finally {
    Pop-Location
    if (Test-Path -LiteralPath $temporary) { Remove-Item -LiteralPath $temporary -Force }
}
