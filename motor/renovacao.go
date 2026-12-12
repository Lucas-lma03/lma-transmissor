package motor

import (
	"context"
	"errors"
	"lmadigital.com.br/transmissor/sistema"
	"net/http"
	"os"
	"runtime"
	"time"

	"lmadigital.com.br/transmissor/ativacao"
	"lmadigital.com.br/transmissor/config"
	"lmadigital.com.br/transmissor/envio"
)

// Renovação da senha (desde a 0.2.0). A ativação deixa neste PC uma credencial do aparelho (protegida como a
// senha). Depois de um "Trocar senha" no painel, o servidor recusa a senha velha (401): o transmissor pede a
// nova à Central com essa credencial e volta ao ar em segundos, sem código e sem ninguém ir ao PC.
// A cada 6 h ele também avisa a Central que está vivo (versão e sistema), sem trocar nada.

const (
	intervaloRenovar = time.Minute   // no máximo 1 pedido de senha por minuto
	intervaloVisto   = 6 * time.Hour // "visto" na Central
	primeiroVisto    = 90 * time.Second
)

// Situações da renovação, para a janela.
const (
	RenovacaoBuscando = "buscando" // pedindo a senha nova à Central
	RenovacaoRecusada = "recusado" // a Central desativou este PC (ativado em outro, ou "Desativar aparelho")
	RenovacaoErro     = "erro"     // a Central não respondeu; tenta de novo no próximo minuto
)

func (m *Motor) enderecoRenovar() string {
	if m.EnderecoRenovar != "" {
		return m.EnderecoRenovar
	}
	return ativacao.EnderecoRenovar()
}

func (m *Motor) laçoRenovacao(ctx context.Context) {
	visto := time.NewTimer(primeiroVisto)
	defer visto.Stop()
	var ultima time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.recusouSenha:
			if time.Since(ultima) < intervaloRenovar {
				continue // o servidor repete a recusa a cada 30 s: no minuto seguinte tenta de novo
			}
			ultima = time.Now()
			m.renovar(ctx, true)
		case <-visto.C:
			visto.Reset(intervaloVisto)
			m.renovar(ctx, false)
		}
	}
}

// renovar fala com a Central. recusada = o servidor acabou de recusar a senha (pode trocar a senha);
// senão é só o "visto" (nunca troca uma senha que está funcionando).
func (m *Motor) renovar(ctx context.Context, recusada bool) {
	cfg := m.Config()
	token := cfg.Token()
	if token == "" || !cfg.Ativada() {
		return // ativado antes da 0.2.0 ou na configuração manual: precisa de código novo
	}
	if recusada {
		m.renovacao.Store(RenovacaoBuscando)
	}
	aparelho, _ := os.Hostname()
	saude := sistema.SaudeAgora()
	cctx, cancelar := context.WithTimeout(ctx, 25*time.Second)
	defer cancelar()
	cli := m.ClienteCentral
	if cli == nil {
		cli = &http.Client{Timeout: 20 * time.Second}
	}
	r, err := ativacao.Renovar(cctx, cli, m.enderecoRenovar(),
		ativacao.PedidoRenovar{Token: token, Aparelho: aparelho, Versao: envio.Versao, Sistema: runtime.GOOS, Saude: &saude})
	switch {
	case errors.Is(err, ativacao.ErrAparelhoRecusado):
		m.renovacao.Store(RenovacaoRecusada)
		m.log("renovação: a Central não reconhece mais este PC (desativado ou ativado em outro)")
		return
	case err != nil:
		if recusada {
			m.renovacao.Store(RenovacaoErro)
		}
		m.log("renovação: " + err.Error())
		return
	}
	if r.Slug != cfg.Slug || r.Host != cfg.Host {
		m.log("renovação: a Central mandou dados de outra rádio; ignorado")
		return
	}
	m.renovacao.Store("")
	if !recusada {
		m.log("renovação: visto na Central")
		return
	}
	atual, _ := cfg.Senha()
	if r.Senha == atual {
		m.log("renovação: a Central tem a mesma senha; o servidor ainda está recusando")
		return
	}
	var errSenha error
	if err := m.Aplicar(func(c *config.Config) { errSenha = c.DefinirSenha(r.Senha) }); err != nil || errSenha != nil {
		m.renovacao.Store(RenovacaoErro)
		m.log("renovação: não consegui guardar a senha nova neste PC")
		return
	}
	m.log("renovação: senha nova recebida da Central; reconectando")
}
