// Pacote config: o que o transmissor guarda no PC da rádio (um arquivo JSON por usuário).
package config

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"lmadigital.com.br/transmissor/audio"
	"lmadigital.com.br/transmissor/envio"
)

type Config struct {
	Formato        int           `json:"formato"`
	Radio          string        `json:"radio"`
	Slug           string        `json:"slug"`
	Host           string        `json:"host"`
	Porta          int           `json:"porta"`
	Montagem       string        `json:"montagem"`
	Usuario        string        `json:"usuario"`
	SenhaProtegida string        `json:"senha_protegida"` // Windows: DPAPI do usuário; outros: só base64 (arquivo 0600)
	Ouvinte        string        `json:"ouvinte"`         // https://<rádio>.aovivo.lmadigital.com.br/stream
	Kbps           int           `json:"kbps"`
	Taxa           int           `json:"taxa"`
	Entrada        audio.Entrada `json:"entrada"`
	ArquivoTitulo  string        `json:"arquivo_titulo"`
	AtivadoEm      string        `json:"ativado_em"`
	GanhoDB        float64       `json:"ganho_db"`        // ajuste de volume na janela (0 = como chega da mesa)
	TokenProtegido string        `json:"token_protegido"` // credencial do aparelho na Central (renova a senha sozinho)
}

// Pasta onde ficam config e registros.
func Pasta() string {
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "LMA Transmissor")
		}
	case "darwin":
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, "Library", "Application Support", "LMA Transmissor")
		}
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "lma-transmissor")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "lma-transmissor")
}

func Caminho() string { return filepath.Join(Pasta(), "config.json") }

// Ativada diz se já tem rádio e senha.
func (c *Config) Ativada() bool { return c != nil && c.Host != "" && c.SenhaProtegida != "" }

func Carregar(caminho string) (*Config, error) {
	b, err := os.ReadFile(caminho)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{Formato: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	c.padroes()
	return &c, nil
}

func (c *Config) padroes() {
	if c.Formato == 0 {
		c.Formato = 1
	}
	if c.Porta == 0 {
		c.Porta = 443
	}
	if c.Montagem == "" {
		c.Montagem = "/stream"
	}
	if c.Usuario == "" {
		c.Usuario = "source"
	}
	if c.Kbps == 0 {
		c.Kbps = 96
	}
	if c.Taxa == 0 {
		c.Taxa = 44100
	}
}

// Salvar grava de forma atômica (arquivo novo + troca), só legível pelo usuário.
func (c *Config) Salvar(caminho string) error {
	c.padroes()
	if err := os.MkdirAll(filepath.Dir(caminho), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := caminho + ".novo"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, caminho)
}

func (c *Config) DefinirSenha(s string) error {
	p, err := proteger([]byte(s))
	if err != nil {
		return err
	}
	c.SenhaProtegida = base64.StdEncoding.EncodeToString(p)
	return nil
}

// DefinirToken guarda a credencial do aparelho protegida como a senha ("" apaga).
func (c *Config) DefinirToken(t string) error {
	if t == "" {
		c.TokenProtegido = ""
		return nil
	}
	p, err := proteger([]byte(t))
	if err != nil {
		return err
	}
	c.TokenProtegido = base64.StdEncoding.EncodeToString(p)
	return nil
}

// Token devolve a credencial do aparelho ("" se a ativação foi antes da 0.2.0 ou manual).
func (c *Config) Token() string {
	if c.TokenProtegido == "" {
		return ""
	}
	b, err := base64.StdEncoding.DecodeString(c.TokenProtegido)
	if err != nil {
		return ""
	}
	t, err := desproteger(b)
	if err != nil {
		return ""
	}
	return string(t)
}

func (c *Config) Senha() (string, error) {
	if c.SenhaProtegida == "" {
		return "", errors.New("sem senha")
	}
	b, err := base64.StdEncoding.DecodeString(c.SenhaProtegida)
	if err != nil {
		return "", err
	}
	s, err := desproteger(b)
	return string(s), err
}

// Destino monta o endereço de envio (a senha é aberta só na memória).
func (c *Config) Destino() (envio.Destino, error) {
	c.padroes()
	s, err := c.Senha()
	if err != nil {
		return envio.Destino{}, err
	}
	return envio.Destino{Host: c.Host, Porta: c.Porta, Montagem: c.Montagem, Usuario: c.Usuario, Senha: s,
		NomeRadio: c.Radio, Kbps: c.Kbps, Taxa: c.Taxa}, nil
}
