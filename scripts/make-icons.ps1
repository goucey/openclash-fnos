# 生成 OpenClash fnOS 应用图标（64 / 256），来源为 OpenClash 项目 Logo
# 用法：powershell -File scripts\make-icons.ps1
param(
    [string]$Logo = "",
    [string]$OutRoot = ""
)

$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.Drawing

$root = Split-Path -Parent $PSScriptRoot
if (-not $OutRoot) { $OutRoot = $root }
if (-not $Logo) {
    $candidates = @(
        "C:\Users\Goucey\AppData\Local\Temp\opencode\openclash-src\img\logo.png",
        (Join-Path $root "assets\logo.png"),
        (Join-Path $root "src\assets\logo.png")
    )
    $Logo = $candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
}
if (-not $Logo -or -not (Test-Path $Logo)) { throw "Logo not found, pass -Logo <path>" }

function New-RoundedRectPath([float]$x, [float]$y, [float]$w, [float]$h, [float]$r) {
    $path = [System.Drawing.Drawing2D.GraphicsPath]::new()
    $d = $r * 2
    $path.AddArc($x, $y, $d, $d, 180, 90)
    $path.AddArc($x + $w - $d, $y, $d, $d, 270, 90)
    $path.AddArc($x + $w - $d, $y + $h - $d, $d, $d, 0, 90)
    $path.AddArc($x, $y + $h - $d, $d, $d, 90, 90)
    $path.CloseFigure()
    return $path
}

function New-Icon([int]$size, [string]$outFile) {
    $bmp = [System.Drawing.Bitmap]::new($size, $size)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
    $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
    $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
    $g.Clear([System.Drawing.Color]::Transparent)

    # 轻微外阴影
    if ($size -ge 128) {
        $shadowPath = New-RoundedRectPath ([float]($size * 0.07)) ([float]($size * 0.085)) ([float]($size * 0.86)) ([float]($size * 0.86)) ([float]($size * 0.2))
        $shadowBrush = [System.Drawing.SolidBrush]::new([System.Drawing.Color]::FromArgb(26, 15, 40, 55))
        $g.FillPath($shadowBrush, $shadowPath)
        $shadowBrush.Dispose(); $shadowPath.Dispose()
    }

    # 圆角方形底：冷白底 + 底部深青色细带
    $pad = [float]($size * 0.07)
    $side = [float]($size - 2 * $pad)
    $radius = [float]($size * 0.2)
    $bgPath = New-RoundedRectPath $pad $pad $side $side $radius
    $p1 = [System.Drawing.PointF]::new($pad, $pad)
    $p2 = [System.Drawing.PointF]::new($pad, ($pad + $side))
    $c1 = [System.Drawing.Color]::FromArgb(255, 250, 253, 252)
    $c2 = [System.Drawing.Color]::FromArgb(255, 228, 241, 238)
    $bgBrush = [System.Drawing.Drawing2D.LinearGradientBrush]::new($p1, $p2, $c1, $c2)
    $g.FillPath($bgBrush, $bgPath)
    $bgBrush.Dispose()

    $g.SetClip($bgPath)
    $band = [System.Drawing.SolidBrush]::new([System.Drawing.Color]::FromArgb(255, 15, 118, 110))
    $bandH = [float]($size * 0.085)
    $g.FillRectangle($band, $pad, ($pad + $side - $bandH), $side, $bandH)
    $band.Dispose()
    $g.ResetClip()

    # 用 OpenClash Logo 绘制居中主体
    $logoImg = [System.Drawing.Image]::FromFile($Logo)
    try {
        $cropX = [int]($logoImg.Width * 0.09)
        $cropY = [int]($logoImg.Height * 0.18)
        $cropW = [int]($logoImg.Width * 0.82)
        $cropH = [int]($logoImg.Height * 0.68)
        $targetW = [float]($side * 0.80)
        $targetH = [float]($targetW * $cropH / $cropW)
        $targetX = [float]($pad + ($side - $targetW) / 2)
        $targetY = [float]($pad + ($side - $bandH - $targetH) / 2 - $size * 0.012)
        $dest = [System.Drawing.RectangleF]::new($targetX, $targetY, $targetW, $targetH)
        $src = [System.Drawing.RectangleF]::new($cropX, $cropY, $cropW, $cropH)
        $g.DrawImage($logoImg, $dest, $src, [System.Drawing.GraphicsUnit]::Pixel)
    }
    finally {
        $logoImg.Dispose()
    }

    # 细边描线
    $borderPen = [System.Drawing.Pen]::new([System.Drawing.Color]::FromArgb(38, 15, 40, 55), [float]($size / 160))
    $g.DrawPath($borderPen, $bgPath)
    $borderPen.Dispose(); $bgPath.Dispose(); $g.Dispose()

    $dir = Split-Path -Parent $outFile
    if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Force -Path $dir | Out-Null }
    $bmp.Save($outFile, [System.Drawing.Imaging.ImageFormat]::Png)
    $bmp.Dispose()
}

New-Icon 64 (Join-Path $OutRoot "ICON.PNG")
New-Icon 256 (Join-Path $OutRoot "ICON_256.PNG")
New-Icon 64 (Join-Path $OutRoot "app\ui\images\icon_64.png")
New-Icon 256 (Join-Path $OutRoot "app\ui\images\icon_256.png")
Write-Host "Icons generated at $OutRoot"
