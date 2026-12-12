; Instalador do LMA Transmissor (Windows 10/11, x64). Inno Setup 6, gratuito.
; Instala só para o usuário (sem pedir administrador), em %LOCALAPPDATA%\Programs\LMA Transmissor,
; com atalho no Menu Iniciar e na Inicialização (abre junto com o Windows, sem janela se já estiver ativado).
; Compilar:  iscc /DVersao=0.1.0 /DOrigem=..\dist instalador\lma-transmissor.iss

#ifndef Versao
  #define Versao "0.0.0"
#endif
#ifndef Origem
  #define Origem "..\dist"
#endif

[Setup]
AppId={{6E2B7C1D-4F8A-4C59-9B0E-3A7D1F2C5E84}
AppName=LMA Transmissor
AppVersion={#Versao}
AppVerName=LMA Transmissor {#Versao}
AppPublisher=LMA Digital
AppPublisherURL=https://lmadigital.com.br
AppSupportURL=https://lmadigital.com.br
AppCopyright=© 2026 LMA Digital
VersionInfoVersion={#Versao}.0
VersionInfoCompany=LMA Digital
VersionInfoDescription=Instalador do LMA Transmissor
VersionInfoProductName=LMA Transmissor
DefaultDirName={localappdata}\Programs\LMA Transmissor
DisableDirPage=yes
DisableProgramGroupPage=yes
DefaultGroupName=LMA Transmissor
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
OutputDir={#Origem}
OutputBaseFilename=LMA-Transmissor-Instalador-{#Versao}
SetupIconFile=..\recursos\icone.ico
; privacidade e mudanças no sistema, mostradas antes de instalar (exigência da SignPath Foundation)
InfoBeforeFile=privacidade.txt
UninstallDisplayIcon={app}\lma-transmissor.exe
UninstallDisplayName=LMA Transmissor
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
CloseApplications=no
RestartApplications=no

[Languages]
Name: "ptbr"; MessagesFile: "compiler:Languages\BrazilianPortuguese.isl"

[Tasks]
Name: "atalhoarea"; Description: "Criar atalho na Área de Trabalho"; Flags: unchecked

[Files]
Source: "{#Origem}\lma-transmissor.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\licencas\*.txt"; DestDir: "{app}\licencas"; Flags: ignoreversion
Source: "privacidade.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; DestName: "LICENSE.txt"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\LMA Transmissor"; Filename: "{app}\lma-transmissor.exe"; Comment: "Transmissor da rádio para o LMA Digital Streaming"
Name: "{userstartup}\LMA Transmissor"; Filename: "{app}\lma-transmissor.exe"; Parameters: "--inicio"; Comment: "Liga o transmissor junto com o Windows"
Name: "{userdesktop}\LMA Transmissor"; Filename: "{app}\lma-transmissor.exe"; Tasks: atalhoarea

[Registry]
; desde a 0.2.1: segunda entrada para ligar com o Windows (se alguém desligar o atalho da pasta Inicializar).
; As duas usam --inicio; a segunda a chegar sai calada.
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "LMA Transmissor"; ValueData: """{app}\lma-transmissor.exe"" --inicio"; Flags: uninsdeletevalue
; desliga a tela "Vamos terminar de configurar seu dispositivo" que o Windows mostra depois de atualizações
; (ela cobre a área de trabalho e atrasa a volta da rádio sem ninguém no PC). Só deste usuário.
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\UserProfileEngagement"; ValueType: dword; ValueName: "ScoobeSystemSettingEnabled"; ValueData: 0; Flags: uninsdeletevalue
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager"; ValueType: dword; ValueName: "SubscribedContent-310093Enabled"; ValueData: 0; Flags: uninsdeletevalue

[Run]
; instalação normal: abre a janela no fim (caixa marcada). Silenciosa (atualização automática, desde a 0.2.0):
; liga o transmissor do jeito de quando o Windows abre, sem janela se a rádio já estiver ativada.
Filename: "{app}\lma-transmissor.exe"; Description: "Abrir o LMA Transmissor"; Flags: nowait postinstall skipifsilent
Filename: "{app}\lma-transmissor.exe"; Parameters: "--inicio"; Flags: nowait; Check: WizardSilent

[UninstallDelete]
; cópia do ajudante e instaladores baixados pela atualização automática (configuração e registros ficam)
Type: filesandordirs; Name: "{userappdata}\LMA Transmissor\atualizacao"

[UninstallRun]
Filename: "{app}\lma-transmissor.exe"; Parameters: "--encerrar"; Flags: waituntilterminated runhidden; RunOnceId: "EncerrarTransmissor"

[Code]
// Atualização: fecha a cópia que estiver rodando, de forma limpa, antes de trocar o programa.
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Codigo: Integer;
  Exe: String;
begin
  Result := '';
  Exe := ExpandConstant('{app}\lma-transmissor.exe');
  if FileExists(Exe) then
    Exec(Exe, '--encerrar', '', SW_HIDE, ewWaitUntilTerminated, Codigo);
end;
