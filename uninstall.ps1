[CmdletBinding()]
param(
    [string]$InstallRoot = $env:USERPROFILE
)

$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT') { throw 'This uninstaller requires Windows.' }
if ([string]::IsNullOrWhiteSpace($InstallRoot)) { throw 'InstallRoot is required.' }
$InstallRoot = [IO.Path]::GetFullPath($InstallRoot)
$binDir = Join-Path $InstallRoot '.local\bin'
$skillDir = [IO.Path]::GetFullPath((Join-Path $InstallRoot '.agents\skills\mpcm'))

# 递归删除前核对绝对路径，只清理安装位置，不接触项目数据。
$rootPrefix = $InstallRoot.TrimEnd('\') + '\'
if (-not $skillDir.StartsWith($rootPrefix, [StringComparison]::OrdinalIgnoreCase) -or
    (Split-Path -Leaf $skillDir) -ne 'mpcm') {
    throw 'Refusing to remove a directory outside the installation root.'
}
foreach ($name in @('mpcm.exe', 'mpcm-view.exe')) {
    $binary = Join-Path $binDir $name
    if (Test-Path -LiteralPath $binary) { Remove-Item -LiteralPath $binary -Force }
}
if (Test-Path -LiteralPath $skillDir) { Remove-Item -LiteralPath $skillDir -Recurse -Force }
Write-Host "Removed mpcm and $skillDir"
