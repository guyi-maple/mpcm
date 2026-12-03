[CmdletBinding()]
param(
    [string]$InstallRoot = $env:USERPROFILE
)

$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT') { throw 'This installer requires Windows.' }
if ([string]::IsNullOrWhiteSpace($InstallRoot)) { throw 'InstallRoot is required.' }
$InstallRoot = [IO.Path]::GetFullPath($InstallRoot)
$binDir = Join-Path $InstallRoot '.local\bin'
$skillDir = Join-Path $InstallRoot '.agents\skills\mpcm'

# 采用系统架构，兼容在 32 位 PowerShell 中安装 64 位程序。
$nativeArch = $env:PROCESSOR_ARCHITEW6432
if (-not $nativeArch) { $nativeArch = $env:PROCESSOR_ARCHITECTURE }
switch ($nativeArch.ToUpperInvariant()) {
    'AMD64' { $arch = 'amd64' }
    'ARM64' { $arch = 'arm64' }
    default { throw "Unsupported architecture: $nativeArch" }
}
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$repo = 'https://github.com/guyi-maple/mpcm'
$archive = "mpcm-windows-$arch.zip"
$tempDir = Join-Path ([IO.Path]::GetTempPath()) ('mpcm-install-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tempDir | Out-Null
try {
    # 只解析一次版本，确保归档和校验清单来自同一 Release。
    Write-Host 'Checking the latest release...'
    $release = Invoke-RestMethod -Uri 'https://api.github.com/repos/guyi-maple/mpcm/releases/latest'
    if (-not $release.tag_name) { throw 'No release found.' }
    $tag = [Uri]::EscapeDataString($release.tag_name)
    $archivePath = Join-Path $tempDir $archive
    $sumsPath = Join-Path $tempDir 'SHA256SUMS'
    Write-Host "Downloading $archive ($($release.tag_name))..."
    Invoke-WebRequest -UseBasicParsing -Uri "$repo/releases/download/$tag/$archive" -OutFile $archivePath
    Invoke-WebRequest -UseBasicParsing -Uri "$repo/releases/download/$tag/SHA256SUMS" -OutFile $sumsPath
    $expected = @(Get-Content -LiteralPath $sumsPath | ForEach-Object {
        if ($_ -match ('^([a-fA-F0-9]{64})\s+\*?' + [regex]::Escape($archive) + '$')) { $Matches[1] }
    })
    if ($expected.Count -ne 1) { throw 'Archive checksum missing or duplicated.' }
    $actual = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash
    if ($actual -ne $expected[0]) { throw 'Archive checksum mismatch.' }
    Expand-Archive -LiteralPath $archivePath -DestinationPath $tempDir
    $packageDir = Join-Path $tempDir "mpcm-windows-$arch"
    $binary = Join-Path $packageDir 'mpcm.exe'
    $skill = Join-Path $packageDir 'skill'
    if (-not (Test-Path -LiteralPath $binary -PathType Leaf) -or
        -not (Test-Path -LiteralPath (Join-Path $skill 'SKILL.md') -PathType Leaf)) {
        throw 'Release does not contain mpcm.exe and the mpcm skill.'
    }
    New-Item -ItemType Directory -Force -Path $binDir, $skillDir | Out-Null
    Copy-Item -LiteralPath $binary -Destination (Join-Path $binDir 'mpcm.exe') -Force
    Get-ChildItem -LiteralPath $skill -Force | Copy-Item -Destination $skillDir -Recurse -Force
    Write-Host "Installed $($release.tag_name) to $binDir and skill to $skillDir"
    if (-not (($env:PATH -split ';').TrimEnd('\') -contains $binDir.TrimEnd('\'))) {
        Write-Host "Add $binDir to your user PATH to run mpcm by name."
    }
}
finally {
    # 仅清理本次创建的临时目录，失败时也不留下下载文件。
    $resolvedTemp = [IO.Path]::GetFullPath($tempDir)
    $tempParent = [IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd('\') + '\'
    if (-not $resolvedTemp.StartsWith($tempParent, [StringComparison]::OrdinalIgnoreCase)) {
        throw 'Refusing to remove a directory outside the temporary directory.'
    }
    Remove-Item -LiteralPath $resolvedTemp -Recurse -Force
}
