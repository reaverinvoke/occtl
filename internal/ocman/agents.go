// agents.go — registro de agentes CLI soportados y su localización.
//
// occtl nació para opencode, pero el egress es genérico: el router local es
// un HTTP proxy estándar y el env HTTPS_PROXY/HTTP_PROXY/ALL_PROXY sirve
// igual para cualquier agente. Hoy soporta:
//
//	opencode   opencode2 / opencode (Bun)
//	pi         pi (badlogic/pi-mono, Node.js)
//	oh-my-pi   omp (fork batteries-included de pi, can1357/oh-my-pi)
package ocman

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"occtl/internal/config"
)

// Agent describe un agente CLI que occtl puede abrir con el egress elegido.
type Agent struct {
	ID        string   // id estable: "opencode", "pi", "oh-my-pi"
	Name      string   // nombre para mostrar
	BinNames  []string // nombres a buscar en PATH (en orden de preferencia)
	ConfigKey string   // clave de config para fijar el binario a mano
	NodeLike  bool     // runtime Node.js: NODE_USE_ENV_PROXY=1 activa el proxy de entorno
}

// Agents es el registro fijo; el orden define el fallback del default.
var Agents = []Agent{
	{ID: "opencode", Name: "OpenCode", BinNames: []string{"opencode2", "opencode"}, ConfigKey: "opencode_bin"},
	{ID: "pi", Name: "pi", BinNames: []string{"pi"}, ConfigKey: "pi_bin", NodeLike: true},
	{ID: "oh-my-pi", Name: "oh-my-pi", BinNames: []string{"omp", "oh-my-pi"}, ConfigKey: "omp_bin", NodeLike: true},
}

// AgentByID devuelve el agente con ese id.
func AgentByID(id string) (Agent, bool) {
	for _, a := range Agents {
		if a.ID == id {
			return a, true
		}
	}
	return Agent{}, false
}

func statBin(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// FindAgent localiza el binario de un agente: override de config
// (agent_bins[id], más el legacy opencode_bin para opencode), después PATH
// y por último las rutas usuales de instalación.
func FindAgent(id string) string {
	ag, ok := AgentByID(id)
	if !ok {
		return ""
	}
	if c, _ := config.Load(); c != nil {
		if p := strings.TrimSpace(c.AgentBins[ag.ID]); statBin(p) {
			return p
		}
		if ag.ID == "opencode" && statBin(c.OpenCodeBin) {
			return c.OpenCodeBin
		}
	}
	for _, name := range ag.BinNames {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	home, _ := os.UserHomeDir()
	for _, base := range []string{filepath.Join(home, ".local", "bin"), "/usr/local/bin", "/usr/bin"} {
		for _, name := range ag.BinNames {
			if p := filepath.Join(base, name); statBin(p) {
				return p
			}
		}
	}
	return ""
}

// ResolveAgent elige el agente a abrir: el pedido explícito, si no el default
// de config y si no el primero que esté instalado (opencode > pi > oh-my-pi).
// Devuelve el agente y la ruta de su binario ("" si no lo encontró).
func ResolveAgent(id string) (Agent, string) {
	if ag, ok := AgentByID(id); ok {
		return ag, FindAgent(ag.ID)
	}
	want := ""
	if c, _ := config.Load(); c != nil {
		want = c.Agent
	}
	if ag, ok := AgentByID(want); ok {
		if p := FindAgent(ag.ID); p != "" {
			return ag, p
		}
	}
	for _, ag := range Agents {
		if ag.ID == want {
			continue
		}
		if p := FindAgent(ag.ID); p != "" {
			return ag, p
		}
	}
	if ag, ok := AgentByID(want); ok {
		return ag, "" // el pedido existe pero no está instalado
	}
	return Agents[0], ""
}

// AgentsStatus para UI/CLI: cada agente con su binario encontrado.
func AgentsStatus() []map[string]any {
	out := []map[string]any{}
	for _, ag := range Agents {
		bin := FindAgent(ag.ID)
		out = append(out, map[string]any{
			"id": ag.ID, "name": ag.Name, "bin": bin, "found": bin != "",
			"config_key": ag.ConfigKey,
		})
	}
	return out
}
