// Pacote recursos: ícones do LMA Transmissor (gerados do símbolo oficial por ferramentas/icones.mjs).
package recursos

import "embed"

//go:embed *.ico *.png
var Arquivos embed.FS

// Bandeja devolve o ícone da bandeja para a situação ("ok", "alerta", "erro"): .ico no Windows, .png no Linux.
func Bandeja(tom, extensao string) []byte {
	b, err := Arquivos.ReadFile("bandeja-" + tom + "." + extensao)
	if err != nil {
		b, _ = Arquivos.ReadFile("bandeja-ok." + extensao)
	}
	return b
}
