package sistema

// Saude: se este PC volta sozinho depois de uma queda de energia (desde a 0.2.1). Vai para a Central no aviso de
// 90 s depois de ligar e no de 6 h, e aparece em "Detalhes". Contrato combinado com a Central em 11/12/2026.
type Saude struct {
	LoginAutomatico  bool   `json:"login_automatico"`    // o Windows entra sozinho no usuário (AutoAdminLogon)
	InicioComWindows bool   `json:"inicio_com_windows"`  // atalho da Inicializar ou registro Run, e não desligado
	WindowsLigadoHaS int64  `json:"windows_ligado_ha_s"` // tempo desde que o PC ligou
	HoraPC           string `json:"hora_pc"`             // RFC 3339 com fuso: a Central compara com a dela
}
