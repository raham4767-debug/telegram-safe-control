; Telegram Safe Control - Inno Setup installer script
; Builds TelegramSafeControl-Setup.exe from dist\TelegramSafeControl.exe

#define MyAppName "Telegram Safe Control"
#define MyAppVersion "2.0.1"
#define MyAppExeName "TelegramSafeControl.exe"

[Setup]
AppId={{8F3A2B41-7C6D-4E9A-9B21-5D4E8A1F0C77}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher=Raham
DefaultDirName={localappdata}\TelegramSafeControl
DefaultGroupName={#MyAppName}
PrivilegesRequired=lowest
OutputDir=dist
OutputBaseFilename=TelegramSafeControl-Setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
DisableProgramGroupPage=yes
UninstallDisplayName={#MyAppName}
CreateUninstallRegKey=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Files]
Source: "dist\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion
Source: "config.example.json"; DestDir: "{app}"; Flags: ignoreversion
; Pehli baar config.json banao; dobara install par purani config overwrite mat karo
Source: "config.example.json"; DestDir: "{app}"; DestName: "config.json"; Flags: onlyifdoesntexist
Source: "README.md"; DestDir: "{app}"; Flags: ignoreversion

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "TelegramSafeControl"; ValueData: """{app}\{#MyAppExeName}"""; Flags: uninsdeletevalue

[UninstallDelete]
Type: filesandordirs; Name: "{app}"

[Run]
Filename: "{app}\{#MyAppExeName}"; Flags: nowait

[Code]
procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
    RegWriteStringValue(HKCU,
      'Software\Microsoft\Windows\CurrentVersion\Uninstall\{8F3A2B41-7C6D-4E9A-9B21-5D4E8A1F0C77}_is1',
      'UninstallString',
      '"' + ExpandConstant('{uninstallexe}') + '" /VERYSILENT /SUPPRESSMSGBOXES /NORESTART');
end;
