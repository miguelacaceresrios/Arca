; Instalador de Arca para Windows (Inno Setup 6.3 o superior).
; Compilar:  iscc /DAppVersion=1.0.0 /DExeDir=<carpeta con arca.exe> packaging\windows\arca.iss
; (herramientas\instalador.ps1 lo hace solo).
;
; Por usuario, sin administrador. arca.exe queda en %LOCALAPPDATA%\Arca, la misma carpeta donde
; Arca guarda sus apps, códigos y datos: así puede actualizarse a sí mismo sin permisos.
; Desinstalar quita arca.exe y los accesos directos; las apps instaladas y sus datos se conservan.

#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif
#ifndef ExeDir
  #define ExeDir "..\..\dist"
#endif

[Setup]
AppId={{B8AAF2AB-3CCE-403B-9A19-1DF07BA9E55C}
AppName=Arca
AppVersion={#AppVersion}
AppVerName=Arca {#AppVersion}
AppPublisher=Isometrical Digital Solutions
DefaultDirName={localappdata}\Arca
DisableProgramGroupPage=yes
DisableDirPage=yes
PrivilegesRequired=lowest
OutputDir={#ExeDir}
OutputBaseFilename=Arca-{#AppVersion}-instalador
SetupIconFile=arca.ico
UninstallDisplayIcon={app}\arca.exe
UninstallDisplayName=Arca
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "es"; MessagesFile: "compiler:Languages\Spanish.isl"

[Tasks]
Name: "desktopicon"; Description: "Crear acceso directo en el escritorio"; GroupDescription: "Accesos directos:"

[Files]
Source: "{#ExeDir}\arca.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\Arca\Arca"; Filename: "{app}\arca.exe"
Name: "{userdesktop}\Arca"; Filename: "{app}\arca.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\arca.exe"; Description: "Abrir Arca ahora"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
; Restos de una actualización (la copia anterior de arca.exe), no datos.
Type: files; Name: "{app}\arca.exe.anterior"
Type: files; Name: "{app}\arca.exe.fallida"

[Messages]
es.FinishedLabel=Arca quedó instalado. Desde ahí instalas, actualizas y abres tus programas. Desinstalar Arca no borra tus apps ni sus datos.
