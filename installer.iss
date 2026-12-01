; Telegram Safe Control - Inno Setup installer script
; Builds TelegramSafeControl-Setup.exe from dist\TelegramSafeControl.exe

#define MyAppName "Telegram Safe Control"
#define MyAppVersion "1.0.0"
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

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "Desktop par shortcut banao"; GroupDescription: "Shortcuts:"

[Files]
Source: "dist\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion
Source: "config.example.json"; DestDir: "{app}"; Flags: ignoreversion
; Pehli baar config.json banao; dobara install par purani config overwrite mat karo
Source: "config.example.json"; DestDir: "{app}"; DestName: "config.json"; Flags: onlyifdoesntexist
Source: "README.md"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; WorkingDir: "{app}"
Name: "{group}\Config kholo (config.json)"; Filename: "{app}\config.json"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; WorkingDir: "{app}"; Tasks: desktopicon

[Run]
Filename: "{app}\config.json"; Description: "config.json kholo aur token + chat ID daalo"; Flags: shellexec postinstall skipifsilent unchecked
Filename: "{app}\{#MyAppExeName}"; Description: "{#MyAppName} chalao"; Flags: nowait postinstall skipifsilent unchecked
