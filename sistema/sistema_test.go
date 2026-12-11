package sistema

import "testing"

func TestGeometriaCabeNaTela(t *testing.T) {
	casos := []struct {
		nome                  string
		esq, topo, dir, baixo int
		altEsperada           int
	}{
		{"1366x768 (barra de 40)", 0, 0, 1366, 728, 704},
		{"1920x1080 em 125% (1536x824)", 0, 0, 1536, 824, 760},
		{"1280x720", 0, 0, 1280, 680, 656},
		{"barra em cima", 0, 48, 1920, 1080, 760},
	}
	for _, c := range casos {
		l, a, x, y := Geometria(c.esq, c.topo, c.dir, c.baixo)
		if a != c.altEsperada {
			t.Errorf("%s: altura %d, esperada %d", c.nome, a, c.altEsperada)
		}
		if x < c.esq || y < c.topo || x+l > c.dir || y+a > c.baixo {
			t.Errorf("%s: janela %dx%d em %d,%d sai da área livre", c.nome, l, a, x, y)
		}
		if c.dir-(x+l) != margemJanela || c.baixo-(y+a) != margemJanela {
			t.Errorf("%s: não ficou no canto de baixo à direita", c.nome)
		}
	}
}
