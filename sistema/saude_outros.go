//go:build !windows

package sistema

import (
	"os"
	"strconv"
	"strings"
	"time"
)

func SaudeAgora() Saude {
	s := Saude{HoraPC: time.Now().Format(time.RFC3339)}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				s.WindowsLigadoHaS = int64(v)
			}
		}
	}
	return s
}
