# OpenClash for fnOS 构建脚本（Windows 包装：通过 WSL 调用 scripts/build.sh）
#
# 用法（在项目根目录）：
#   powershell -ExecutionPolicy Bypass -File scripts\build.ps1                  # 构建 amd64（默认）
#   powershell -ExecutionPolicy Bypass -File scripts\build.ps1 -Arch arm64      # 构建 arm64
#   powershell -ExecutionPolicy Bypass -File scripts\build.ps1 -Distro Ubuntu-22.04
#
# 前置条件：
#   - 已安装 WSL2 及对应发行版
#   - WSL 内可用 Go 1.23+ 与 fnpack（详见 README / docs/VERIFY.md）
param(
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64",
    [string]$Distro = "Ubuntu-20.04",
    [switch]$Keep
)

$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$winPath = $root
if ($winPath -notmatch '^([A-Za-z]):\\(.*)$') {
    throw "项目路径不是 Windows 盘符路径：$winPath"
}
$drive = $Matches[1].ToLower()
$rest = $Matches[2].Replace('\', '/')
$wslPath = "/mnt/$drive/$rest"

$bargs = @("--arch", $Arch)
if ($Keep) { $bargs += "--keep" }

$cmd = "cd '" + $wslPath + "' && bash scripts/build.sh " + ($bargs -join " ")
Write-Host "WSL ($Distro): $cmd"
& wsl -d $Distro -- bash -c $cmd
if ($LASTEXITCODE -ne 0) {
    throw "构建失败（退出码 $LASTEXITCODE）"
}

Write-Host ""
Write-Host "最近生成的 FPK："
Get-ChildItem (Join-Path $root "dist") -Filter "*.fpk" |
    Sort-Object LastWriteTime -Descending |
    Select-Object -First 5 Name, @{ Name = "MB"; Expression = { [math]::Round($_.Length / 1MB, 1) } }, LastWriteTime |
    Format-Table -AutoSize | Out-String | Write-Host
