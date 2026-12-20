package main

import (
	"context"
	"fmt"
	"strconv"

	"occtl/internal/app"
	"occtl/internal/config"
	"occtl/internal/egress"
	"occtl/internal/ocman"
	"occtl/internal/paths"
	"occtl/internal/router"
	"occtl/internal/xlog"
)

// GUI es el objeto bindeado al frontend Wails. Todos los métodos son
// llamados desde JS con await y devuelven estructuras serializables.
type GUI struct {
	ctx context.Context
	a   *app.App
}

func (g *GUI) startup(ctx context.Context) {
	g.ctx = ctx
	a, err := app.New()
	if err != nil {
		return
	}
	g.a = a
}

// ---------- estado general ----------

// Status devuelve todo el estado para el panel principal.
func (g *GUI) Status() map[string]any { return g.a.Status() }

// Doctor devuelve los checks de diagnóstico.
func (g *GUI) Doctor() []map[string]any { return g.a.Doctor() }

// Probe consulta la IP de egress actual.
func (g *GUI) Probe() egress.ProbeResult { return g.a.ProbeCurrent() }

// Logs devuelve las últimas n líneas del log de occtl.
func (g *GUI) Logs(n int) []string {
	if n <= 0 {
		n = 200
	}
	l := xlog.New(paths.LogFile(), false)
	return l.Tail(n)
}

// TorLog devuelve las últimas n líneas del log de Tor embebido.
func (g *GUI) TorLog(n int) []string {
	if n <= 0 {
		n = 100
	}
	l := xlog.New(paths.TorLog(), false)
	return l.Tail(n)
}

// ---------- egress ----------

// SwitchMode cambia el modo persistente.
func (g *GUI) SwitchMode(mode, warpName string) (map[string]any, error) {
	if err := g.a.SwitchMode(config.Mode(mode), warpName); err != nil {
		return nil, err
	}
	return g.Status(), nil
}

// TorUp / TorDown / TorRotate / TorStatus.
func (g *GUI) TorUp() (string, error)   { return g.a.Mgr.TorUp() }
func (g *GUI) TorDown()                 { g.a.Mgr.TorDown() }
func (g *GUI) TorRotate() error         { return g.a.Mgr.TorRotate() }
func (g *GUI) TorStatus() egress.Status { return g.a.Mgr.TorStatus() }

// ---------- warp ----------

func (g *GUI) WarpAdd(name string) (map[string]any, error) {
	svc, err := g.a.Mgr.WarpAdd(name)
	if err != nil {
		return nil, err
	}
	return map[string]any{"name": svc.Name, "port": svc.Port}, nil
}
func (g *GUI) WarpUp(name string) (string, error) { return g.a.Mgr.WarpUp(name) }
func (g *GUI) WarpDown(name string)               { g.a.Mgr.WarpDown(name) }
func (g *GUI) WarpRotate(name string) error       { return g.a.Mgr.WarpRotate(name) }
func (g *GUI) WarpList() []map[string]any         { return g.a.Mgr.WarpList() }
func (g *GUI) WarpSetDefault(name string) error {
	g.a.Cfg.WarpDefault = name
	return g.a.Cfg.Save()
}

// ---------- agentes ----------

// Agents lista los agentes CLI soportados con su binario encontrado.
func (g *GUI) Agents() []map[string]any { return ocman.AgentsStatus() }

// AgentDefault devuelve el id del agente por defecto (config o el primero
// instalado).
func (g *GUI) AgentDefault() string { ag, _ := ocman.ResolveAgent(g.a.Cfg.Agent); return ag.ID }

// ---------- launch ----------

// Launch abre el agente pedido en cwd con el modo actual.
func (g *GUI) Launch(mode, warpName, cwd string, ocArgs []string, agent string) (*app.LaunchResult, error) {
	if mode == "" {
		mode = string(g.a.Cfg.Mode)
	}
	if warpName == "" && mode == string(config.ModeWarp) {
		warpName = g.a.Cfg.WarpDefault
	}
	return g.a.Launch(config.Mode(mode), warpName, cwd, ocArgs, agent)
}

// OpenCodeBin devuelve la ruta del binario opencode encontrado (legacy).
func (g *GUI) OpenCodeBin() string { return ocman.FindAgent("opencode") }

// RouterInfo devuelve puerto + upstream persistido.
func (g *GUI) RouterInfo() map[string]any {
	p, u := router.ReadRouterMeta()
	return map[string]any{"port": p, "upstream": u, "up": router.IsUp(p)}
}

// ---------- config ----------

// GetConfig / SetConfig.
func (g *GUI) GetConfig() *config.Config { return g.a.Cfg }
func (g *GUI) SetConfigKV(key, value string) error {
	switch key {
	case "mode":
		g.a.Cfg.Mode = config.Mode(value)
	case "agent":
		if value != "" {
			if _, ok := ocman.AgentByID(value); !ok {
				return fmt.Errorf("agente desconocido: %s (opencode|pi|oh-my-pi)", value)
			}
		}
		g.a.Cfg.Agent = value
	case "warp_default":
		g.a.Cfg.WarpDefault = value
	case "custom_proxy":
		g.a.Cfg.CustomProxy = value
	case "opencode_bin":
		g.a.Cfg.OpenCodeBin = value
	case "pi_bin":
		g.a.Cfg.SetAgentBin("pi", value)
	case "omp_bin":
		g.a.Cfg.SetAgentBin("oh-my-pi", value)
	default:
		if err := setNumeric(g.a.Cfg, key, value); err != nil {
			return err
		}
	}
	return g.a.Cfg.Save()
}

func setNumeric(c *config.Config, key, value string) error {
	n, err := strconv.Atoi(value)
	if err != nil {
		return err
	}
	switch key {
	case "router_port":
		c.RouterPort = n
	case "tor_socks":
		c.TorSocks = n
	case "tor_control":
		c.TorControl = n
	default:
		return &unknownKeyError{key}
	}
	return nil
}

type unknownKeyError struct{ key string }

func (e *unknownKeyError) Error() string { return "clave desconocida: " + e.key }
