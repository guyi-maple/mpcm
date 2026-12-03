# 使用本地发布包替代网络，验证真实安装/卸载脚本而不修改当前用户安装。
$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$testRoot = Join-Path ([IO.Path]::GetTempPath()) ('mpcm-install-test-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $testRoot | Out-Null
$oldArch = $env:PROCESSOR_ARCHITECTURE
$oldNativeArch = $env:PROCESSOR_ARCHITEW6432

function Assert-True($Condition, [string]$Message) {
    if (-not $Condition) { throw $Message }
}

function Invoke-RestMethod {
    param($Uri)
    Assert-True ($Uri -eq 'https://api.github.com/repos/guyi-maple/mpcm/releases/latest') 'Unexpected release lookup.'
    return @{ tag_name = 'test-v1' }
}

function Invoke-WebRequest {
    param([switch]$UseBasicParsing, $Uri, $OutFile)
    Assert-True ($Uri.StartsWith('https://github.com/guyi-maple/mpcm/releases/download/test-v1/')) 'Release version was not pinned.'
    Copy-Item -LiteralPath (Join-Path $fixture ([IO.Path]::GetFileName($Uri))) -Destination $OutFile
}

try {
    foreach ($arch in @('amd64', 'arm64')) {
        $env:PROCESSOR_ARCHITECTURE = 'x86'
        $env:PROCESSOR_ARCHITEW6432 = $arch.ToUpperInvariant()
        $fixture = Join-Path $testRoot "fixture-$arch"
        $package = Join-Path $fixture "mpcm-windows-$arch"
        New-Item -ItemType Directory -Path (Join-Path $package 'skill\references') -Force | Out-Null
        Set-Content -LiteralPath (Join-Path $package 'mpcm.exe') -Value "binary-$arch"
        Set-Content -LiteralPath (Join-Path $package 'skill\SKILL.md') -Value 'skill'
        Set-Content -LiteralPath (Join-Path $package 'skill\references\guide.md') -Value 'guide'
        $archive = "mpcm-windows-$arch.zip"
        $archivePath = Join-Path $fixture $archive
        Compress-Archive -LiteralPath $package -DestinationPath $archivePath
        $sums = Join-Path $fixture 'SHA256SUMS'
        $hash = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash
        Set-Content -LiteralPath $sums -Value "$hash  $archive"
        # 安装目录含空格；不影响用户原有配置和项目文件。
        $installRoot = Join-Path $testRoot "user space-$arch"
        & (Join-Path $repoRoot 'install.ps1') -InstallRoot $installRoot
        $binary = Join-Path $installRoot '.local\bin\mpcm.exe'
        $skillDir = Join-Path $installRoot '.agents\skills\mpcm'
        Assert-True ((Get-FileHash -LiteralPath $binary).Hash -eq (Get-FileHash -LiteralPath (Join-Path $package 'mpcm.exe')).Hash) 'Installed binary differs.'
        Assert-True (Test-Path -LiteralPath (Join-Path $skillDir 'references\guide.md')) 'Nested skill file missing.'
        # 更新覆盖同名文件。
        Set-Content -LiteralPath $binary -Value 'old binary'
        & (Join-Path $repoRoot 'install.ps1') -InstallRoot $installRoot
        Assert-True ((Get-Content -LiteralPath $binary -Raw).Trim() -eq "binary-$arch") 'Update failed.'
        # 校验失败必须发生在任何安装写入之前。
        Set-Content -LiteralPath $sums -Value ((('0' * 64) + "  $archive"))
        $failed = $false
        try { & (Join-Path $repoRoot 'install.ps1') -InstallRoot $installRoot }
        catch { $failed = $_.Exception.Message -match 'checksum mismatch' }
        Assert-True $failed 'Invalid checksum was accepted.'
        Assert-True ((Get-Content -LiteralPath $binary -Raw).Trim() -eq "binary-$arch") 'Failed install changed the binary.'
        $projectDir = Join-Path $installRoot 'project\.project'
        New-Item -ItemType Directory -Path $projectDir -Force | Out-Null
        $projectFile = Join-Path $projectDir 'project.yaml'
        Set-Content -LiteralPath $projectFile -Value 'preserved'
        $unrelated = Join-Path $installRoot '.local\bin\other.exe'
        Set-Content -LiteralPath $unrelated -Value 'preserved'
        & (Join-Path $repoRoot 'uninstall.ps1') -InstallRoot $installRoot
        & (Join-Path $repoRoot 'uninstall.ps1') -InstallRoot $installRoot
        Assert-True (-not (Test-Path -LiteralPath $binary)) 'Binary remains after uninstall.'
        Assert-True (-not (Test-Path -LiteralPath $skillDir)) 'Skill remains after uninstall.'
        Assert-True ((Test-Path -LiteralPath $projectFile) -and (Test-Path -LiteralPath $unrelated)) 'Uninstall removed unrelated files.'
    }
    Write-Host 'Windows install/update/checksum/uninstall tests passed (amd64 and arm64).'
}
finally {
    $env:PROCESSOR_ARCHITECTURE = $oldArch
    $env:PROCESSOR_ARCHITEW6432 = $oldNativeArch
    $resolvedTest = [IO.Path]::GetFullPath($testRoot)
    $tempPrefix = [IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd('\') + '\'
    if (-not $resolvedTest.StartsWith($tempPrefix, [StringComparison]::OrdinalIgnoreCase)) { throw 'Unsafe test cleanup path.' }
    Remove-Item -LiteralPath $resolvedTest -Recurse -Force
}
