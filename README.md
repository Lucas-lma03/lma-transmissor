# LMA Transmissor

Programa de código aberto que leva o áudio do computador de uma rádio ao **LMA Digital Streaming**, para os ouvintes do site e dos aplicativos da rádio. Funciona no **Windows 10/11** e no **Linux** (x64).

Ele tem só o necessário para transmitir com qualidade e sem parar:

- captura a entrada de som escolhida (mesa, placa de som, microfone);
- gera **MP3 96 kbps, 44,1 kHz, estéreo** (LAME 3.100);
- envia na **porta 443 com TLS** (a mesma de qualquer site, sem porta incomum para firewall, modem ou provedor);
- manda o **nome da música** a partir do arquivo de "tocando agora" do programa da rádio (UTF-8 ou ANSI do Windows);
- **reconecta sozinho** (percebe a queda da internet em 8 s e volta assim que a rede volta), liga junto com o sistema e impede a suspensão enquanto transmite;
- fica no **ícone perto do relógio** (verde no ar, amarelo em alerta, vermelho fora) e mostra situação, ouvintes agora, medidores de som e o título atual.

O transmissor só fala com servidores do LMA Digital Streaming (`*.streaming.lmadigital.com.br`). Ele é ativado com um **código de ativação** que a equipe da LMA Digital passa para a rádio, que entrega o endereço e a senha de envio; o operador não digita senha.

## Baixar
Na página [Releases](https://github.com/Lucas-lma03/lma-transmissor/releases):

- **Windows:** `LMA-Transmissor-Instalador.exe` (instala só para o usuário, sem pedir administrador).
- **Linux:** `lma-transmissor-linux.tar.gz` → `tar xzf lma-transmissor-linux.tar.gz && cd lma-transmissor-linux-* && ./instalar.sh`.
- `SHA256SUMS.txt` traz as somas de conferência.

Cada versão é compilada pela [esteira pública](.github/workflows/transmissor.yml) a partir deste código, inclusive o LAME, que é compilado do pacote original `terceiros/lame-3.100.tar.gz`. Antes de publicar, o programa e o instalador passam pelo Microsoft Defender com as assinaturas do dia.

## Privacidade
O programa envia pela internet **somente**:

- o áudio da entrada escolhida e o nome da música, para o servidor da rádio ativada;
- o código de ativação, o nome do computador, a versão e o sistema, para `painel.lmadigital.com.br`, só no momento da ativação;
- uma leitura da página pública de status da rádio, para mostrar os ouvintes.

*This program will not transfer any information to other networked systems unless specifically requested by the user or the person installing or operating it.* Não há propaganda, rastreamento nem estatística de uso. O texto completo, mostrado também durante a instalação, está em [instalador/privacidade.txt](instalador/privacidade.txt).

## O que muda no sistema
- **Windows:** programa em `%LOCALAPPDATA%\Programs\LMA Transmissor`; configuração e registros em `%APPDATA%\LMA Transmissor` (senha protegida pela DPAPI do Windows); atalhos no Menu Iniciar e na Inicialização. Para remover: Configurações › Aplicativos › LMA Transmissor › Desinstalar.
- **Linux:** programa em `~/.local/share/lma-transmissor`, atalho no menu e início automático da sessão (`~/.config/autostart`); `./desinstalar.sh` remove (`--tudo` apaga também a configuração).
- A janela é servida só para o próprio computador (`127.0.0.1`, porta sorteada, chave de sessão) e aberta no Edge ou no Chrome em modo de aplicativo.

## Compilar
Requisitos: Go 1.27 com CGO, [zig](https://ziglang.org) 0.17.1 como compilador C cruzado e [go-winres](https://github.com/tc-hib/go-winres) 0.3.3.

```sh
ZIG=$(command -v zig) TRABALHO=/tmp/lame ./ferramentas/lame-compilar.sh   # LAME do código-fonte (terceiros/lame-<sistema>/)
CC_WINDOWS=/tmp/lame/bin/cc-windows CC_LINUX=/tmp/lame/bin/cc-linux ./ferramentas/compilar.sh
```
A saída fica em `dist/`. Não há compactador de executável. O instalador do Windows sai com [Inno Setup 6](https://jrsoftware.org/isinfo.php) (`iscc`).

## Licença
Código da LMA Digital sob a [licença MIT](LICENSE). Os componentes de terceiros mantêm as próprias licenças (LAME: LGPL 2; miniaudio; malgo; fyne.io/systray: Apache 2.0; godbus; golang.org/x/sys; Go; fontes OFL 1.1), com os textos completos em [licencas/](licencas/LICENCAS.txt). O nome e o logo da LMA Digital são marcas da LMA Digital e não fazem parte da licença MIT.

## Política de assinatura de código (Code signing policy)
Assinatura de código gratuita pedida à SignPath Foundation (em análise). Quando aprovada, vale: *Free code signing provided by [SignPath.io](https://about.signpath.io), certificate by [SignPath Foundation](https://signpath.org).*

- **Autores e revisores (committers and reviewers):** [Lucas-lma03](https://github.com/Lucas-lma03)
- **Aprovadores (approvers):** [Lucas-lma03](https://github.com/Lucas-lma03)
- Só são assinados os arquivos compilados por esta esteira, a partir deste repositório; cada versão é aprovada à mão antes de assinar.
- Todos os membros usam autenticação de dois fatores no GitHub e na SignPath.

Contato: contato@lmadigital.com.br

---

## English summary
**LMA Transmissor** is a small open-source audio source client for radio stations that broadcast through the LMA Digital Streaming service (Icecast 2.5). It captures the selected audio input, encodes MP3 (96 kbps, 44.1 kHz, LAME 3.100) and sends it over TLS on port 443 (HTTP PUT, SNI per station). It also updates the "now playing" title from a text file written by the station's playout software. It reconnects automatically, starts with the system, prevents sleep while on air, and shows its status in the system tray and in a local window served only on 127.0.0.1. Windows 10/11 and Linux (x64).

- **Privacy:** this program will not transfer any information to other networked systems unless specifically requested by the user or the person installing or operating it. It only sends the station's audio and song title to the station's streaming server, and the activation code to the LMA Digital panel when the operator activates it. No ads, tracking or telemetry. The policy is shown during installation.
- **Build:** fully reproducible from this repository by the public GitHub Actions workflow, including LAME built from the original source tarball. No executable packers.
- **License:** MIT for LMA Digital code; third-party components under their own OSI-approved licenses (LGPL-2, Apache-2.0, BSD, MIT-0/Unlicense, OFL-1.1).
- **Code signing policy:** see the section above. Committers, reviewers and approvers: Lucas-lma03. MFA is enabled for all members.
