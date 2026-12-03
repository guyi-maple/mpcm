#ifndef Arch
  #error Arch must be amd64 or arm64
#endif
#ifndef AppVersion
  #define AppVersion "0.0.0-dev"
#endif
#ifndef OutputDir
  #define OutputDir "..\..\dist"
#endif
#if Arch == "amd64"
  #define AllowedArch "x64compatible and not arm64"
#elif Arch == "arm64"
  #define AllowedArch "arm64"
#else
  #error Unsupported Arch
#endif

[Setup]
AppId={{D9D09BC1-3944-4B7F-9DD7-2A700F2F7908}
AppName=mpcm
AppVersion={#AppVersion}
AppPublisher=mpcm
AppPublisherURL=https://github.com/guyi-maple/mpcm
DefaultDirName={localappdata}\Programs\mpcm
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed={#AllowedArch}
ArchitecturesInstallIn64BitMode={#AllowedArch}
OutputDir={#OutputDir}
OutputBaseFilename=mpcm-setup-windows-{#Arch}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ChangesEnvironment=yes
UninstallDisplayIcon={app}\mpcm.exe

[Files]
Source: "..\..\dist\mpcm-windows-{#Arch}\mpcm.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\skills\mpcm\*"; DestDir: "{%USERPROFILE}\.agents\skills\mpcm"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Code]
const
  EnvKey = 'Environment';
  InstallKey = 'Software\mpcm\Installer';
  SystemEnvKey = 'SYSTEM\CurrentControlSet\Control\Session Manager\Environment';

// 比较 PATH 条目时忽略大小写、尾部斜杠和常见的用户目录变量。
function NormalPath(Value: String): String;
begin
  Value := Trim(Value);
  if Length(Value) >= 2 then
    if (Value[1] = '"') and (Value[Length(Value)] = '"') then
      Value := Copy(Value, 2, Length(Value) - 2);
  Value := Lowercase(Value);
  StringChangeEx(Value, '%userprofile%', Lowercase(ExpandConstant('{%USERPROFILE}')), True);
  StringChangeEx(Value, '%localappdata%', Lowercase(ExpandConstant('{localappdata}')), True);
  StringChangeEx(Value, '/', '\', True);
  while (Length(Value) > 3) and (Value[Length(Value)] = '\') do
    Delete(Value, Length(Value), 1);
  Result := Lowercase(Value);
end;

function LastPathPosition(const Value, Target: String; var StartPos, EndPos: Integer): Boolean;
var I, Start: Integer; Part: String; IsEnd: Boolean;
begin
  Result := False;
  Start := 1;
  for I := 1 to Length(Value) + 1 do begin
    IsEnd := I > Length(Value);
    if not IsEnd then IsEnd := Value[I] = ';';
    if IsEnd then begin
      Part := Copy(Value, Start, I - Start);
      if NormalPath(Part) = NormalPath(Target) then begin
        StartPos := Start;
        EndPos := I - 1;
        Result := True;
      end;
      Start := I + 1;
    end;
  end;
end;

procedure AddUserPath;
var UserPath, SystemPath, Target: String; A, B: Integer; Owned: Cardinal;
begin
  Target := ExpandConstant('{app}');
  if not RegQueryStringValue(HKCU, EnvKey, 'Path', UserPath) then begin
    if RegValueExists(HKCU, EnvKey, 'Path') then RaiseException('User PATH is not a string value.');
    UserPath := '';
  end;
  if not RegQueryStringValue(HKLM, SystemEnvKey, 'Path', SystemPath) then SystemPath := '';
  if LastPathPosition(UserPath, Target, A, B) or LastPathPosition(SystemPath, Target, A, B) then exit;
  // 保留已有尾分号；卸载时只移除本次添加的分隔符和条目。
  if UserPath = '' then UserPath := Target
  else UserPath := UserPath + ';' + Target;
  // 先记录归属；如果 PATH 写入失败，撤销本次新建的标记。
  if not RegQueryDWordValue(HKCU, InstallKey, 'PathOwned', Owned) then begin
    if not RegWriteDWordValue(HKCU, InstallKey, 'PathOwned', 1) then
      RaiseException('Cannot record PATH ownership.');
    Owned := 0;
  end else Owned := 1;
  if not RegWriteExpandStringValue(HKCU, EnvKey, 'Path', UserPath) then begin
    if Owned = 0 then RegDeleteValue(HKCU, InstallKey, 'PathOwned');
    RaiseException('Cannot update the user PATH.');
  end;
end;

procedure RemoveOwnedPath;
var UserPath, Target: String; A, B: Integer; Owned: Cardinal;
begin
  if not RegQueryDWordValue(HKCU, InstallKey, 'PathOwned', Owned) or (Owned <> 1) then exit;
  Target := ExpandConstant('{app}');
  if RegQueryStringValue(HKCU, EnvKey, 'Path', UserPath) and LastPathPosition(UserPath, Target, A, B) then begin
    if A > 1 then Delete(UserPath, A - 1, B - A + 2)
    else if B < Length(UserPath) then Delete(UserPath, A, B - A + 2)
    else Delete(UserPath, A, B - A + 1);
    if not RegWriteExpandStringValue(HKCU, EnvKey, 'Path', UserPath) then begin
      MsgBox('Unable to remove mpcm from the user PATH; remove it manually.', mbError, MB_OK);
      exit;
    end;
  end;
  RegDeleteValue(HKCU, InstallKey, 'PathOwned');
  RegDeleteKeyIfEmpty(HKCU, InstallKey);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then AddUserPath;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then RemoveOwnedPath;
end;
