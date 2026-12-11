// atualizacao-lma: chave e manifesto da atualização automática do LMA Transmissor (uso da equipe LMA).
//
//	gerar --privada -|arquivo        cria um par Ed25519: a privada vai para o arquivo (ou para a saída, "-",
//	                                 para ir direto ao cofre: … | lma-env set TRANSMISSOR_CHAVE_ATUALIZACAO);
//	                                 a pública sai na saída de erro (com "-") ou na saída normal.
//	publicar --instalador arq --versao 0.2.1 --url https://… [--quando madrugada|agora] [--radios a,b]
//	         [--chave-env TRANSMISSOR_CHAVE_ATUALIZACAO] [--chave-publica base64] --saida pasta
//	                                 grava atualizacao.json e atualizacao.sig e confere a assinatura com a chave
//	                                 pública do programa (ou a informada, na esteira) antes de terminar.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lmadigital.com.br/transmissor/atualizacao"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "uso: atualizacao-lma gerar|publicar …")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "gerar":
		gerar(os.Args[2:])
	case "publicar":
		publicar(os.Args[2:])
	default:
		fmt.Fprintln(os.Stderr, "comando desconhecido:", os.Args[1])
		os.Exit(2)
	}
}

func falhar(f string, a ...any) {
	fmt.Fprintf(os.Stderr, f+"\n", a...)
	os.Exit(1)
}

func gerar(args []string) {
	fs := flag.NewFlagSet("gerar", flag.ExitOnError)
	privada := fs.String("privada", "", `"-" (saída, para o cofre) ou arquivo`)
	fs.Parse(args)
	if *privada == "" {
		falhar("informe --privada")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		falhar("gerar: %v", err)
	}
	semente := base64.StdEncoding.EncodeToString(priv.Seed())
	publica := base64.StdEncoding.EncodeToString(pub)
	if *privada == "-" {
		fmt.Print(semente)
		fmt.Fprintln(os.Stderr, publica)
		return
	}
	if err := os.WriteFile(*privada, []byte(semente), 0o600); err != nil {
		falhar("gravar a privada: %v", err)
	}
	fmt.Println(publica)
}

func publicar(args []string) {
	fs := flag.NewFlagSet("publicar", flag.ExitOnError)
	inst := fs.String("instalador", "", "instalador .exe desta versão")
	versao := fs.String("versao", "", "versão (x.y.z)")
	url := fs.String("url", "", "endereço do instalador no GitHub Releases")
	quando := fs.String("quando", "madrugada", "madrugada ou agora")
	radios := fs.String("radios", "", "só estas rádios (slugs separados por vírgula); vazio = todas")
	chaveEnv := fs.String("chave-env", "TRANSMISSOR_CHAVE_ATUALIZACAO", "variável com a chave privada")
	chavePub := fs.String("chave-publica", "", "esteira: chave pública de teste (padrão: a do programa)")
	saida := fs.String("saida", "", "pasta de saída")
	fs.Parse(args)
	if *inst == "" || *versao == "" || *url == "" || *saida == "" {
		falhar("informe --instalador, --versao, --url e --saida")
	}
	semente, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv(*chaveEnv)))
	if err != nil || len(semente) != ed25519.SeedSize {
		falhar("chave privada ausente ou inválida em %s", *chaveEnv)
	}
	priv := ed25519.NewKeyFromSeed(semente)
	dados, err := os.ReadFile(*inst)
	if err != nil {
		falhar("instalador: %v", err)
	}
	soma := sha256.Sum256(dados)
	m := atualizacao.Manifesto{Versao: *versao, Sistema: "windows", Instalador: *url, Sha256: hex.EncodeToString(soma[:]),
		Tamanho: int64(len(dados)), Quando: *quando, Publicado: time.Now().UTC().Format(time.RFC3339)}
	if *radios != "" {
		for _, r := range strings.Split(*radios, ",") {
			if r = strings.TrimSpace(r); r != "" {
				m.Radios = append(m.Radios, r)
			}
		}
	}
	js, _ := json.MarshalIndent(m, "", "  ")
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, js)))

	pubTxt := atualizacao.ChavePublica
	if *chavePub != "" {
		pubTxt = *chavePub
	}
	pub, err := base64.StdEncoding.DecodeString(pubTxt)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		falhar("chave pública inválida")
	}
	// mesma conferência do programa (exceto o sistema, que aqui é sempre windows)
	if !ed25519.Verify(pub, js, mustDecode(string(sig))) {
		falhar("a chave do cofre NÃO corresponde à chave pública do programa: nada gravado")
	}
	if err := os.MkdirAll(*saida, 0o755); err != nil {
		falhar("%v", err)
	}
	if err := os.WriteFile(filepath.Join(*saida, "atualizacao.json"), js, 0o644); err != nil {
		falhar("%v", err)
	}
	if err := os.WriteFile(filepath.Join(*saida, "atualizacao.sig"), sig, 0o644); err != nil {
		falhar("%v", err)
	}
	fmt.Printf("manifesto %s: versão %s, %d bytes, sha256 %s, quando=%s, rádios=%v\n", *saida, m.Versao, m.Tamanho, m.Sha256, m.Quando, m.Radios)
}

func mustDecode(s string) []byte {
	b, _ := base64.StdEncoding.DecodeString(s)
	return b
}
