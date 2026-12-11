//go:build !windows

package sistema

func areaLivre() (esq, topo, dir, baixo int, ok bool) { return 0, 0, 0, 0, false }
