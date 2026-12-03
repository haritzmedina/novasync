#define MyAppName "NovaSync"
#ifndef MyAppVersion
#define MyAppVersion "1.0.0"
#endif
#define MyAppPublisher "NovaSync"
#define MyAppExeName "novasync.exe"
#ifndef RclonePath
#define RclonePath "D:\Installers\rclone.exe"
#endif

[Setup]
AppId={{8D6E7B42-3A5D-4B21-9A7B-7E9EE0062AF7}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
AllowNoIcons=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
OutputDir=..\dist
OutputBaseFilename=NovaSync-Setup-{#MyAppVersion}
SetupIconFile=..\build\windows\icon.ico
UninstallDisplayIcon={app}\novasync.ico
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=yes

[Languages]
Name: "spanish"; MessagesFile: "compiler:Languages\Spanish.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"
Name: "addtopath"; Description: "Añadir novasync-cli al PATH del usuario"; GroupDescription: "Opciones adicionales:"; Flags: unchecked

[Files]
Source: "..\bin\novasync.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\bin\novasync-cli.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\build\windows\icon.ico"; DestDir: "{app}"; DestName: "novasync.ico"; Flags: ignoreversion
#ifexist RclonePath
Source: "{#RclonePath}"; DestDir: "{app}"; Flags: ignoreversion
#endif

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\novasync.ico"
Name: "{group}\Desinstalar {#MyAppName}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\novasync.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\novasync-cli.exe"; Parameters: "schedule sync-all"; Flags: runhidden waituntilterminated
Filename: "{app}\{#MyAppExeName}"; Description: "{cm:LaunchProgram,{#StringChange(MyAppName, '&', '&&')}}"; Flags: nowait postinstall skipifsilent

[UninstallRun]
Filename: "{app}\novasync-cli.exe"; Parameters: "schedule delete-all"; Flags: runhidden waituntilterminated; RunOnceId: "CleanScheduledTasks"

[Registry]
Root: HKCU; Subkey: "Software\Classes\AppUserModelId\NovaSync.App"; ValueType: string; ValueName: "DisplayName"; ValueData: "NovaSync"; Flags: uninsdeletekey
Root: HKCU; Subkey: "Software\Classes\AppUserModelId\NovaSync.App"; ValueType: string; ValueName: "IconUri"; ValueData: "{app}\novasync.ico"; Flags: uninsdeletekey

[Code]
const
  EnvKey = 'Environment';

procedure AddToUserPath(Dir: string);
var
  Paths: string;
begin
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths) then
    Paths := '';
  if Pos(';' + UpperCase(Dir) + ';', ';' + UpperCase(Paths) + ';') = 0 then
  begin
    if (Paths <> '') and (Paths[Length(Paths)] <> ';') then
      Paths := Paths + ';';
    Paths := Paths + Dir;
    RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths);
  end;
end;

procedure RemoveFromUserPath(Dir: string);
var
  Paths, UpperPaths, UpperDir: string;
  P: Integer;
begin
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths) then
    Exit;
  UpperPaths := ';' + UpperCase(Paths) + ';';
  UpperDir := ';' + UpperCase(Dir) + ';';
  P := Pos(UpperDir, UpperPaths);
  if P > 0 then
  begin
    Delete(Paths, P, Length(Dir) + 1);
    if (Length(Paths) > 0) and (Paths[1] = ';') then
      Delete(Paths, 1, 1);
    if (Length(Paths) > 0) and (Paths[Length(Paths)] = ';') then
      Delete(Paths, Length(Paths), 1);
    RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths);
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if (CurStep = ssPostInstall) and WizardIsTaskSelected('addtopath') then
    AddToUserPath(ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  DataDir: string;
begin
  if CurUninstallStep = usPostUninstall then
  begin
    RemoveFromUserPath(ExpandConstant('{app}'));
    DataDir := ExpandConstant('{%USERPROFILE}\.novasync');
    if (not UninstallSilent) and DirExists(DataDir) then
    begin
      if MsgBox('¿Deseas eliminar también la configuración, base de datos y credenciales guardadas en ' + DataDir + '?', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
        DelTree(DataDir, True, True, True);
    end;
  end;
end;
