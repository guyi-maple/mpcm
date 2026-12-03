param([Parameter(Mandatory=$true)][string]$Installer)
$ErrorActionPreference = 'Stop'
$testRoot = Join-Path ([IO.Path]::GetTempPath()) ('mpcm-setup-test-' + [Guid]::NewGuid().ToString('N'))
$installDir = Join-Path $testRoot 'app with spaces'
$skillDir = Join-Path $env:USERPROFILE '.agents\skills\mpcm'
$marker = Join-Path $skillDir ('user-file-' + [Guid]::NewGuid().ToString('N'))
$envKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
if (-not $envKey) { throw 'Cannot open user environment registry key.' }
$originalPath = $envKey.GetValue('Path', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
$originalKind = if ($null -ne $originalPath) { $envKey.GetValueKind('Path') } else { $null }
if (Test-Path 'HKCU:\Software\mpcm\Installer') { throw 'Refusing to overwrite an existing mpcm installer registration.' }
if (Test-Path (Join-Path $skillDir 'SKILL.md')) { throw 'Refusing to overwrite an existing mpcm skill.' }
function Assert-True($condition, [string]$message) { if (-not $condition) { throw $message } }
function Run-Installer {
    $p = Start-Process -FilePath $Installer -ArgumentList @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART','/SP-',"/DIR=`"$installDir`"") -Wait -PassThru
    if ($p.ExitCode -ne 0) { throw "Installer exited $($p.ExitCode)." }
}
function Run-Uninstaller {
    $uninstaller = Join-Path $installDir 'unins000.exe'
    Assert-True (Test-Path -LiteralPath $uninstaller) 'Uninstaller missing.'
    $p = Start-Process -FilePath $uninstaller -ArgumentList @('/VERYSILENT','/SUPPRESSMSGBOXES','/NORESTART') -Wait -PassThru
    if ($p.ExitCode -ne 0) { throw "Uninstaller exited $($p.ExitCode)." }
}
function Get-UserPath { return [string]$envKey.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames) }
try {
    New-Item -ItemType Directory -Force -Path $testRoot, $skillDir | Out-Null
    Set-Content -LiteralPath $marker -Value 'preserve user data'
    $baseline = 'C:\mpcm-existing-one;C:\mpcm-existing-two;'
    $envKey.SetValue('Path', $baseline, [Microsoft.Win32.RegistryValueKind]::ExpandString)
    Run-Installer
    Assert-True (Test-Path (Join-Path $installDir 'mpcm.exe')) 'Executable missing.'
    Assert-True (Test-Path (Join-Path $skillDir 'SKILL.md')) 'Skill missing.'
    Assert-True ((Get-UserPath) -eq "$baseline;$installDir") 'PATH was not appended correctly.'
    Run-Installer
    Assert-True ((Get-UserPath) -eq "$baseline;$installDir") 'Upgrade duplicated PATH.'
    Run-Uninstaller
    Assert-True ((Get-UserPath) -eq $baseline) 'Uninstall removed unrelated PATH entries.'
    Assert-True (Test-Path -LiteralPath $marker) 'Uninstall removed unrelated user data.'
    Assert-True (-not (Test-Path (Join-Path $installDir 'mpcm.exe'))) 'Executable remains after uninstall.'
    # PATH 已包含该目录时，安装程序不应声称拥有它或在卸载时删除。
    $preexisting = "$baseline;$installDir"
    $envKey.SetValue('Path', $preexisting, [Microsoft.Win32.RegistryValueKind]::ExpandString)
    Run-Installer
    Assert-True ((Get-UserPath) -eq $preexisting) 'Existing PATH was modified.'
    Run-Uninstaller
    Assert-True ((Get-UserPath) -eq $preexisting) 'Pre-existing PATH entry was removed.'
    Write-Host 'Windows setup install, upgrade, PATH ownership, and uninstall tests passed.'
}
finally {
    if ($null -eq $originalPath) { $envKey.DeleteValue('Path', $false) }
    else { $envKey.SetValue('Path', $originalPath, $originalKind) }
    $envKey.Dispose()
    if (Test-Path -LiteralPath $marker) { Remove-Item -LiteralPath $marker -Force }
    if (Test-Path -LiteralPath $testRoot) { Remove-Item -LiteralPath $testRoot -Recurse -Force }
}
