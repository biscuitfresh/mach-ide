; Inno Setup script for Mach IDE Windows x64 Installer (.exe)
; Compiled in CI with:
;   iscc /DAppVersion=1.10.0 /DStageDir=... /DOutputDir=... packaging\windows\mach.iss

#ifndef AppVersion
  #define AppVersion "1.10.0"
#endif
#ifndef StageDir
  #define StageDir "..\..\dist\win-stage"
#endif
#ifndef OutputDir
  #define OutputDir "..\..\dist"
#endif

[Setup]
AppId={{8F6E3D7A-9B24-4C91-9A5E-1B0D7C5F4E20}
AppName=Mach IDE
AppVersion={#AppVersion}
AppVerName=Mach IDE {#AppVersion}
AppPublisher=Mach Contributors
AppPublisherURL=https://github.com/biscuitfresh/mach-ide
DefaultDirName={autopf}\Mach IDE
DefaultGroupName=Mach IDE
AllowNoIcons=yes
LicenseFile=..\..\LICENSE-MIT
OutputDir={#OutputDir}
OutputBaseFilename=mach-ide-{#AppVersion}-windows-x64-setup
SetupIconFile=..\..\apps\mach_desktop\windows\runner\resources\app_icon.ico
UninstallDisplayIcon={app}\mach_desktop.exe
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ChangesEnvironment=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"
Name: "addtopath"; Description: "Add Mach IDE (`mach` and `mach-cli`) to your user PATH"; GroupDescription: "Command-line tools:"

[Files]
Source: "{#StageDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{group}\Mach IDE"; Filename: "{sys}\wscript.exe"; Parameters: "//B ""{app}\mach-gui.vbs"""; WorkingDir: "{app}"; IconFilename: "{app}\mach_desktop.exe"
Name: "{group}\Uninstall Mach IDE"; Filename: "{uninstallexe}"
Name: "{autodesktop}\Mach IDE"; Filename: "{sys}\wscript.exe"; Parameters: "//B ""{app}\mach-gui.vbs"""; WorkingDir: "{app}"; IconFilename: "{app}\mach_desktop.exe"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Environment"; ValueType: expandsz; ValueName: "Path"; ValueData: "{olddata};{app}"; Check: NeedsAddPath(ExpandConstant('{app}')); Tasks: addtopath

[Run]
Filename: "{sys}\wscript.exe"; Parameters: "//B ""{app}\mach-gui.vbs"""; Description: "Launch Mach IDE"; Flags: nowait postinstall skipifsilent

[Code]
function NeedsAddPath(Param: string): boolean;
var
  OrigPath: string;
begin
  if not RegQueryStringValue(HKEY_CURRENT_USER, 'Environment', 'Path', OrigPath) then
  begin
    Result := True;
    exit;
  end;
  Result := Pos(';' + Uppercase(Param) + ';', ';' + Uppercase(OrigPath) + ';') = 0;
end;
