param(
    [Parameter(Mandatory = $true)]
    [string]$PayloadPath
)

$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing

$catalogPath = Join-Path $PayloadPath 'assets/aula-catalog'
$manifestPath = Join-Path $PayloadPath 'SOURCE_MANIFEST.json'
$manifest = Get-Content -LiteralPath $manifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
$maxEdge = 640
$bytesSaved = 0

foreach ($file in Get-ChildItem -LiteralPath $catalogPath -Filter '*.png' -File) {
    $original = [System.Drawing.Image]::FromFile($file.FullName)
    try {
        $edge = [Math]::Max($original.Width, $original.Height)
        if ($edge -le $maxEdge) {
            continue
        }

        $scale = $maxEdge / $edge
        $width = [Math]::Max(1, [int][Math]::Round($original.Width * $scale))
        $height = [Math]::Max(1, [int][Math]::Round($original.Height * $scale))
        $bitmap = [System.Drawing.Bitmap]::new($width, $height, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
        try {
            $graphics = [System.Drawing.Graphics]::FromImage($bitmap)
            $attributes = [System.Drawing.Imaging.ImageAttributes]::new()
            try {
                $graphics.CompositingMode = [System.Drawing.Drawing2D.CompositingMode]::SourceCopy
                $graphics.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
                $attributes.SetWrapMode([System.Drawing.Drawing2D.WrapMode]::TileFlipXY)
                $bounds = [System.Drawing.Rectangle]::new(0, 0, $width, $height)
                $graphics.DrawImage($original, $bounds, 0, 0, $original.Width, $original.Height, [System.Drawing.GraphicsUnit]::Pixel, $attributes)
            } finally {
                $attributes.Dispose()
                $graphics.Dispose()
            }
            $encoded = [IO.MemoryStream]::new()
            try {
                $bitmap.Save($encoded, [System.Drawing.Imaging.ImageFormat]::Png)
                $imageBytes = $encoded.ToArray()
            } finally {
                $encoded.Dispose()
            }
        } finally {
            $bitmap.Dispose()
        }
    } finally {
        $original.Dispose()
    }

    if ($imageBytes.Length -ge $file.Length) {
        continue
    }
    $manifestEntry = $manifest.files.PSObject.Properties["assets/aula-catalog/$($file.Name)"]
    if ($null -eq $manifestEntry) {
        throw "Catalog image is missing from the payload manifest: $($file.Name)"
    }
    $bytesSaved += $file.Length - $imageBytes.Length
    [IO.File]::WriteAllBytes($file.FullName, $imageBytes)
    $manifestEntry.Value = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
}

$manifestJson = ($manifest | ConvertTo-Json -Depth 5) + [Environment]::NewLine
[IO.File]::WriteAllText($manifestPath, $manifestJson, [Text.UTF8Encoding]::new($false))
Write-Output "Reduced installer artwork by $bytesSaved bytes."
