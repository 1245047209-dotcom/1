param(
    [string]$OutputPath = (Join-Path $PSScriptRoot 'NexusWebView.exe'),
    [string]$AssetsPath = (Join-Path $PSScriptRoot '../assets')
)

$ErrorActionPreference = 'Stop'
$framework = Join-Path $env:WINDIR 'Microsoft.NET/Framework64/v4.0.30319'
$compiler = Join-Path $framework 'csc.exe'
$icon = (Resolve-Path -LiteralPath (Join-Path $AssetsPath 'nexus.ico')).Path
$output = [IO.Path]::GetFullPath($OutputPath)

$references = @(
    (Join-Path $framework 'System.Windows.Forms.dll'),
    (Join-Path $framework 'System.Drawing.dll'),
    (Join-Path $framework 'System.Web.Extensions.dll'),
    (Join-Path $PSScriptRoot 'Microsoft.Web.WebView2.Core.dll'),
    (Join-Path $PSScriptRoot 'Microsoft.Web.WebView2.WinForms.dll')
) | ForEach-Object { '/reference:' + $_ }

Push-Location -LiteralPath $PSScriptRoot
try {
    & $compiler /nologo /target:winexe /platform:x64 /optimize+ /codepage:65001 `
        ('/win32icon:' + $icon) ('/out:' + $output) @references `
        NexusWebView.cs
    if ($LASTEXITCODE -ne 0) { throw "Nexus WebView2 shell compilation failed with exit code $LASTEXITCODE." }
} finally {
    Pop-Location
}
