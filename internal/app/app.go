// Package app es la capa de orquestación: dado un modo de egress, sube el
// backend, apunta el router local, arma el env de opencode y lo abre.
// Tanto la GUI de Wails como el CLI usan estas funciones.
package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"occtl/internal/config"
	"occtl/internal/egress"
	"occtl/internal/ocman"
	"occtl/internal/paths"
	"occtl/internal/router"
	"occtl/internal/xlog"
)

// App es la instancia de orquestación (GUI o CLI).
type App struct {
	Cfg *config.Config
	Log *xlog.Logger
	Mgr *egress.Manager
}

// New carga config + crea el manager.
func New() (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	_ = paths.Ensure()
	log := xlog.New(paths.LogFile(), false)
	return &App{Cfg: cfg, Log: log, Mgr: egress.New(cfg, log)}, nil
}

// LaunchResult es lo que pasó al abrir el agente.
type LaunchResult struct {
	Mode      config.Mode `json:"mode"`
	Agent     string      `json:"agent"`     // id del agente abierto (opencode, pi, oh-my-pi)
	FellBack  bool        `json:"fell_back"` // true si cayó a direct
	RouterURL string      `json:"router_url"`
	EgressIP  string      `json:"egress_ip,omitempty"`
	Detail    string      `json:"detail,omitempty"`
}

// UpstreamFor sube el backend del modo y devuelve la URL local del proxy
// ("" = directo). Es el único punto donde se decide el egress.
func (a *App) UpstreamFor(mode config.Mode, warpName string) (string, error) {
	switch mode {
	case config.ModeDirect:
		return "", nil
	case config.ModeWarp:
		return a.Mgr.WarpUp(warpName)
	case config.ModeTor:
		return a.Mgr.TorUp()
	case config.ModeCustom:
		if err := egress.ValidateProxyURL(a.Cfg.CustomProxy); err != nil {
			return "", fmt.Errorf("custom_proxy inválido: %w", err)
		}
		return a.Cfg.CustomProxy, nil
	case config.ModeGG:
		// gg es proxy por-comando: el upstream es el node configurado en gg;
		// occtl lo usa para comandos sueltos, no como router persistente.
		return "", fmt.Errorf("modo gg se usa con `occtl gg run <cmd>`")
	}
	return "", fmt.Errorf("modo desconocido: %s", mode)
}

// Launch abre el agente CLI pedido (opencode, pi, oh-my-pi; "" = default)
// en cwd con el egress pedido.
// Con fallback directo cuando el egress pedido no responde y el config lo permite.
func (a *App) Launch(mode config.Mode, warpName string, cwd string, ocArgs []string, agentID string) (*LaunchResult, error) {
	res := &LaunchResult{Mode: mode}
	proxy, err := a.UpstreamFor(mode, warpName)
	if err != nil {
		if a.Cfg.FallbackDirect && mode != config.ModeDirect {
			a.Log.Logf("launch: egress %s falló (%v); cayendo a directo", mode, err)
			res.FellBack = true
			res.Mode = config.ModeDirect
			proxy = ""
		} else {
			return nil, err
		}
	}

	// Verificar el egress de verdad con la traza (15s máx).
	if p := egress.Probe(orProxyURL(proxy), 15*time.Second); p.IP == "" && p.Err != "" && mode != config.ModeDirect && !res.FellBack {
		a.Log.Logf("launch: probe de egress falló: %s", p.Err)
		if a.Cfg.FallbackDirect {
			res.FellBack = true
			res.Mode = config.ModeDirect
			proxy = ""
		}
	}

	// Router local: siempre el mismo puerto; el upstream cambia.
	routerURL, err := router.Apply(a.Cfg.RouterPort, proxy, a.Log)
	if err != nil {
		return nil, fmt.Errorf("router: %w", err)
	}
	res.RouterURL = routerURL

	// Aislamiento por egress.
	var extra map[string]string
	if mode == config.ModeWarp {
		cDir, sDir, dDir := ocman.IsolatedEnvDirs(config.ModeWarp, orDefault(warpName, a.Cfg.WarpDefault))
		extra = map[string]string{
			"XDG_CONFIG_HOME": cDir,
			"XDG_STATE_HOME":  sDir,
			"XDG_DATA_HOME":   dDir,
		}
	}
	if len(a.Cfg.ExtraEnv) > 0 {
		for k, v := range a.Cfg.ExtraEnv {
			if extra == nil {
				extra = map[string]string{}
			}
			extra[k] = v
		}
	}

	ag, bin := ocman.ResolveAgent(agentID)
	if bin == "" {
		return nil, fmt.Errorf("%s no encontrado (instalalo en el PATH o fijalo con: occtl config set %s <ruta>)",
			ag.Name, ag.ConfigKey)
	}
	if ag.NodeLike {
		// Los agentes sobre Node >= 24 solo respetan HTTPS_PROXY con esta
		// variable; en Bun (opencode) y versiones viejas es inofensiva.
		if extra == nil {
			extra = map[string]string{}
		}
		extra["NODE_USE_ENV_PROXY"] = "1"
	}
	res.Agent = ag.ID
	env := ocman.Env(routerURL, extra)
	pid, err := ocman.Run(bin, cwd, env, ocArgs, true)
	if err != nil {
		return nil, fmt.Errorf("%s: %w (bin=%q)", ag.ID, err, bin)
	}
	res.Detail = "pid " + strconv.Itoa(pid)

	// Registrar la sesión (por si hay que verla/matarla desde la UI).
	_ = a.recordSession(res, pid, warpName, cwd)

	// Guardar modo activo.
	a.Cfg.Mode = res.Mode
	a.Cfg.LastEgressIP = orProbeIP(proxy)
	_ = a.Cfg.Save()
	return res, nil
}

// Probe consulta el egress actual (para la UI).
func (a *App) ProbeCurrent() egress.ProbeResult {
	proxy, err := a.UpstreamFor(a.Cfg.Mode, a.Cfg.WarpDefault)
	if err != nil {
		return egress.ProbeResult{Through: "", Err: err.Error()}
	}
	return egress.Probe(orProxyURL(proxy), 12*time.Second)
}

// SwitchMode cambia el modo persistente y baja/levanta backends según toca.
func (a *App) SwitchMode(mode config.Mode, warpName string) error {
	// Apagar el backend anterior si era tor/warp.
	if a.Cfg.Mode == config.ModeTor && mode != config.ModeTor {
		a.Mgr.TorDown()
	}
	if a.Cfg.Mode == config.ModeWarp && mode != config.ModeWarp && warpName == "" {
		a.Mgr.WarpDown("")
	}
	a.Cfg.Mode = mode
	if mode == config.ModeWarp && warpName != "" {
		a.Cfg.WarpDefault = warpName
	}
	if err := a.Cfg.Save(); err != nil {
		return err
	}
	// Pre-subir el nuevo backend para que el cambio sea real.
	proxy, err := a.UpstreamFor(mode, warpName)
	if err != nil {
		return err
	}
	_, err = router.Apply(a.Cfg.RouterPort, proxy, a.Log)
	return err
}

// Status junta el estado global para la UI.
func (a *App) Status() map[string]any {
	proxy, err := a.UpstreamFor(a.Cfg.Mode, a.Cfg.WarpDefault)
	if err != nil {
		proxy = ""
	}
	rPort, rUp := router.ReadRouterMeta()
	defAg, _ := ocman.ResolveAgent(a.Cfg.Agent)
	return map[string]any{
		"mode":          string(a.Cfg.Mode),
		"warp_default":  a.Cfg.WarpDefault,
		"router_port":   a.Cfg.RouterPort,
		"router_up":     router.IsUp(a.Cfg.RouterPort),
		"router_meta":   map[string]any{"port": rPort, "upstream": rUp},
		"proxy":         proxy,
		"bins":          egress.BinStatus(),
		"agents":        ocman.AgentsStatus(),
		"agent_default": defAg.ID,
		"opencode_bin":  ocman.FindAgent("opencode"), // compat con UIs viejas
		"tor":           a.Mgr.TorStatus(),
		"warp":          a.Mgr.WarpList(),
	}
}

// Doctor devuelve diagnósticos completos (para la UI y `occtl doctor`).
func (a *App) Doctor() []map[string]any {
	var out []map[string]any
	add := func(name, status, detail string) {
		out = append(out, map[string]any{"check": name, "ok": status == "ok", "status": status, "detail": detail})
	}
	// Binarios.
	for _, n := range []string{"wgcf", "wireproxy", "tor", "gg"} {
		p := egress.FindBin(n)
		if p != "" {
			add("bin "+n, "ok", p)
		} else {
			add("bin "+n, "warn", "no encontrado (opcional según modo)")
		}
	}
	// Agentes CLI soportados (el egress sirve igual para todos).
	for _, ag := range ocman.Agents {
		if p := ocman.FindAgent(ag.ID); p != "" {
			add("agente "+ag.ID, "ok", p)
		} else {
			add("agente "+ag.ID, "warn", "no encontrado (opcional; fijalo con occtl config set "+ag.ConfigKey+" <ruta>)")
		}
	}
	// Router.
	if router.IsUp(a.Cfg.RouterPort) {
		_, up := router.ReadRouterMeta()
		add("router", "ok", "127.0.0.1:"+strconv.Itoa(a.Cfg.RouterPort)+" upstream="+orDefault(up, "directo"))
	} else {
		add("router", "warn", "no escucha (arranca al abrir opencode)")
	}
	// Probe de egress actual.
	if p := a.ProbeCurrent(); p.Err == "" {
		add("egress", "ok", "ip="+p.IP+" warp="+p.Warp)
	} else {
		add("egress", "fail", p.Err)
	}
	// WARP services.
	for _, s := range a.Mgr.WarpList() {
		st := "ok"
		if !s["running"].(bool) {
			st = "warn"
		}
		add("warp "+s["name"].(string), st, "puerto "+strconv.Itoa(s["port"].(int)))
	}
	return out
}

// TorStatusExpuesto para UI.
func (a *App) TorStatus() egress.Status { return a.Mgr.TorStatus() }

func (a *App) recordSession(res *LaunchResult, pid int, warpName, cwd string) error {
	s := ocman.Session{
		Mode:      res.Mode,
		WarpName:  warpName,
		Cwd:       cwd,
		Pid:       pid,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Router:    res.RouterURL,
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(paths.StateRoot(), "last-session.json"), raw, 0o600)
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func orProxyURL(p string) string { return p }

func orProbeIP(proxy string) string {
	if proxy == "" {
		return ""
	}
	r := egress.Probe(proxy, 8*time.Second)
	return r.IP
}
