// Comando CLI de occtl: subcomandos estilo pi-bansos para controlar el
// egress de opencode sin abrir la GUI. Compila como binario standalone
// (go build ./cmd/occtl) y como parte de la app Wails (mismo paquete app).
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"occtl/internal/app"
	"occtl/internal/config"
	"occtl/internal/egress"
	"occtl/internal/ocman"
	"occtl/internal/paths"
	"occtl/internal/xlog"
)

const version = "0.2.0"

func usage() {
	fmt.Print(`occtl - controla cómo corre tu agente CLI (opencode, pi, oh-my-pi) y qué red usa

Agentes CLI soportados (el egress funciona igual para todos):
  opencode     opencode2 / opencode (el original)
  pi           pi de badlogic/pi-mono (Node.js)
  oh-my-pi     omp, fork batteries-included de pi (can1357/oh-my-pi)

Modos de egress (el mismo concepto de siempre: "por dónde sale el tráfico"):
  direct        tu IP de ISP
  warp          servicio WARP propio (wgcf + wireproxy, IP de Cloudflare)
  tor           Tor embebido (el gateway suele rechazarlo)
  gg            proxy por-comando vía gg (daeuniverse/gg)
  custom        cualquier socks5:// o http:// tuyo

Uso:
  occtl run [--mode M] [--agent A] [--warp N] [--dry-run] [--] [args agente...]
                 abre el agente con el egreso elegido (default: el activo)
  occtl agents                     lista agentes soportados y su binario
  occtl egress [direct|warp [N]|tor|custom <url>|gg]
                 cambia el modo persistente (levanta/baja backends)
  occtl warp init [nombres...]      crea servicios WARP (default salida-1..3)
  occtl warp add|list|start|stop|rotate|rm|default|status [N]
  occtl tor on|off|rotate|status    Tor embebido
  occtl gg run [--node <link>] <cmd...>   corre un comando a través de gg
  occtl gg config -w key=value      configurar gg (nodo/subscription)
  occtl probe                       IP de egreso actual (traza Cloudflare)
  occtl status                      estado global: modo, router, binarios
  occtl doctor                      diagnóstico completo
  occtl logs [n]                    últimas n líneas del log (default 80)
  occtl config [get|set <k> <v>]    ver / cambiar config
                                    (agent, pi_bin, omp_bin, opencode_bin...)
  occtl version | help

Ejemplos:
  occtl egress warp salida-1 && occtl run
  occtl run --agent pi --mode warp
  occtl config set agent oh-my-pi
  occtl tor rotate
  occtl gg run --node ss://... curl -s https://cloudflare.com/cdn-cgi/trace
`)
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		os.Exit(0)
	}
	// Ayuda inmediata sin tocar estado.
	if args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		usage()
		os.Exit(0)
	}
	if args[0] == "version" || args[0] == "--version" || args[0] == "-v" {
		fmt.Println("occtl " + version)
		os.Exit(0)
	}

	a, err := app.New()
	if err != nil {
		fatal("cargar config: %v", err)
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "run":
		doRun(a, rest)
	case "agents":
		doAgents(a)
	case "egress":
		doEgress(a, rest)
	case "warp":
		doWarp(a, rest)
	case "tor":
		doTor(a, rest)
	case "gg":
		doGG(a, rest)
	case "probe":
		doProbe(a)
	case "status":
		doStatus(a)
	case "doctor":
		doDoctor(a)
	case "logs":
		doLogs(rest)
	case "config":
		doConfig(a, rest)
	default:
		fmt.Fprintf(os.Stderr, "subcomando desconocido: %s\n\n", cmd)
		usage()
		os.Exit(2)
	}
}

// ------------------------------- run --------------------------------------

func doRun(a *app.App, args []string) {
	mode := a.Cfg.ResolveMode("")
	warpName := a.Cfg.WarpDefault
	agent := a.Cfg.Agent
	dry := false
	var ocArgs []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--mode", "-m":
			if i+1 < len(args) {
				i++
				mode = config.Mode(args[i])
			}
		case "--agent", "-A":
			if i+1 < len(args) {
				i++
				agent = args[i]
			}
		case "--warp", "-w":
			if i+1 < len(args) {
				i++
				warpName = args[i]
			}
		case "--dry-run":
			dry = true
		case "--":
			ocArgs = append(ocArgs, args[i+1:]...)
			i = len(args)
		default:
			ocArgs = append(ocArgs, args[i])
		}
	}
	ag, bin := ocman.ResolveAgent(agent)
	if dry {
		fmt.Printf("dry-run: abriría %s con modo=%s warp=%s cwd=%s args=%v bin=%q\n",
			ag.ID, mode, orDefault(warpName, "-"), cwd(), ocArgs, bin)
		return
	}
	if mode == config.ModeWarp {
		warpName = orDefault(warpName, a.Cfg.WarpDefault)
	}
	res, err := a.Launch(mode, warpName, cwd(), ocArgs, agent)
	if err != nil {
		fatal("run: %v", err)
	}
	if res.FellBack {
		fmt.Println("aviso: egress pedido falló; el agente corrió en DIRECTO")
	}
	fmt.Printf("%s terminó (modo=%s egress_ip=%s)\n", res.Agent, res.Mode, orDefault(res.EgressIP, "-"))
}

// ------------------------------ agents ------------------------------------

func doAgents(a *app.App) {
	defAg, _ := ocman.ResolveAgent(a.Cfg.Agent)
	def := defAg.ID
	fmt.Println("agentes CLI soportados (el egress sirve igual para todos):")
	for _, s := range ocman.AgentsStatus() {
		bin := orDefault(s["bin"].(string), "FALTA")
		mark := ""
		if s["id"].(string) == def {
			mark = "  (default)"
		}
		fmt.Printf("  %-10s %-10s %s%s\n", s["id"], s["name"], bin, mark)
	}
	fmt.Println("(fijar un binario a mano: occtl config set pi_bin <ruta>)")
}

// ------------------------------ egress ------------------------------------

func doEgress(a *app.App, args []string) {
	if len(args) == 0 {
		fmt.Printf("modo activo: %s\n", a.Cfg.Mode)
		return
	}
	mode := config.Mode(args[0])
	warpName := ""
	switch mode {
	case config.ModeWarp:
		if len(args) > 1 {
			warpName = args[1]
		}
	case config.ModeCustom:
		if len(args) > 1 {
			a.Cfg.CustomProxy = args[1]
		}
		if err := egress.ValidateProxyURL(a.Cfg.CustomProxy); err != nil {
			fatal("proxy custom inválido: %v", err)
		}
	case config.ModeDirect, config.ModeTor, config.ModeGG:
	default:
		fatal("modo desconocido: %s (direct|warp [N]|tor|gg|custom <url>)", args[0])
	}
	if err := a.SwitchMode(mode, warpName); err != nil {
		fatal("egress: %v", err)
	}
	fmt.Printf("modo activo: %s\n", a.Cfg.Mode)
}

// ------------------------------- warp -------------------------------------

func doWarp(a *app.App, args []string) {
	if len(args) == 0 {
		doWarp(a, []string{"list"})
		return
	}
	switch args[0] {
	case "init":
		names := args[1:]
		if len(names) == 0 {
			for _, n := range []string{"salida-1", "salida-2", "salida-3"} {
				if _, err := a.Mgr.WarpAdd(n); err != nil {
					warn("warp init %s: %v", n, err)
				} else {
					ok("warp %s creado", n)
				}
			}
			return
		}
		for _, n := range names {
			if _, err := a.Mgr.WarpAdd(n); err != nil {
				warn("warp add %s: %v", n, err)
			} else {
				ok("warp %s creado", n)
			}
		}
	case "add":
		if len(args) < 2 {
			fatal("uso: occtl warp add <nombre>")
		}
		svc, err := a.Mgr.WarpAdd(args[1])
		if err != nil {
			fatal("warp add: %v", err)
		}
		ok("warp %s creado (puerto %d)", svc.Name, svc.Port)
	case "list":
		svcs := a.Mgr.WarpList()
		if len(svcs) == 0 {
			fmt.Println("  (sin servicios WARP; crealos con: occtl warp init)")
			break
		}
		for _, s := range svcs {
			state := "parado"
			if s["running"].(bool) {
				state = "corriendo"
			}
			fmt.Printf("  %-12s puerto %-5d %s\n", s["name"], s["port"], state)
		}
	case "start":
		name := pick(args)
		proxy, err := a.Mgr.WarpUp(name)
		if err != nil {
			fatal("warp start: %v", err)
		}
		ok("warp %s arriba: %s", orDefault(name, a.Cfg.WarpDefault), proxy)
	case "stop":
		name := pick(args)
		a.Mgr.WarpDown(name)
		ok("warp %s detenido", orDefault(name, a.Cfg.WarpDefault))
	case "rotate":
		name := pick(args)
		if err := a.Mgr.WarpRotate(name); err != nil {
			fatal("warp rotate: %v", err)
		}
		ok("warp %s rotado (cuenta nueva)", orDefault(name, a.Cfg.WarpDefault))
	case "rm":
		if len(args) < 2 {
			fatal("uso: occtl warp rm <nombre>")
		}
		// no implementado en v0.1: el estado es barato de dejar
		warn("warp rm: usa --warp otro nombre o borra %s", paths.WarpRoot())
	case "default":
		if len(args) < 2 {
			fmt.Println(a.Cfg.WarpDefault)
			return
		}
		a.Cfg.WarpDefault = args[1]
		_ = a.Cfg.Save()
		ok("warp default = %s", args[1])
	case "status":
		name := pick(args)
		proxy, err := a.Mgr.WarpUp(name)
		if err != nil {
			fmt.Printf("warp %s caído: %v\n", orDefault(name, a.Cfg.WarpDefault), err)
			return
		}
		p := egress.Probe(proxy, 15*time.Second)
		fmt.Printf("warp %s: %s ip=%s warp=%s\n", orDefault(name, a.Cfg.WarpDefault), proxy, p.IP, p.Warp)
	default:
		fatal("warp: subcomando desconocido %s", args[0])
	}
}

func pick(args []string) string {
	if len(args) > 1 {
		return args[1]
	}
	return ""
}

// ------------------------------- tor --------------------------------------

func doTor(a *app.App, args []string) {
	if len(args) == 0 {
		st := a.Mgr.TorStatus()
		fmt.Printf("tor: running=%v %s\n", st.Running, orDefault(st.Detail, ""))
		return
	}
	switch args[0] {
	case "on":
		proxy, err := a.Mgr.TorUp()
		if err != nil {
			fatal("tor on: %v", err)
		}
		ok("tor arriba: %s", proxy)
	case "off":
		a.Mgr.TorDown()
		ok("tor detenido")
	case "rotate":
		if err := a.Mgr.TorRotate(); err != nil {
			fatal("tor rotate: %v", err)
		}
		ok("circuito nuevo (NEWNYM)")
	case "status":
		st := a.Mgr.TorStatus()
		p := egress.Probe(orDefault(st.Proxy, ""), 15*time.Second)
		fmt.Printf("tor: running=%v ip=%s err=%s\n", st.Running, p.IP, p.Err)
	default:
		fatal("tor: subcomando desconocido %s", args[0])
	}
}

// ------------------------------- gg ---------------------------------------

func doGG(a *app.App, args []string) {
	if len(args) == 0 {
		fatal("gg: falta run|config")
	}
	switch args[0] {
	case "run":
		node := ""
		var cmd []string
		rest := args[1:]
		for i := 0; i < len(rest); i++ {
			if rest[i] == "--node" && i+1 < len(rest) {
				node = rest[i+1]
				i++
				continue
			}
			cmd = append(cmd, rest[i])
		}
		if len(cmd) == 0 {
			fatal("gg run: falta el comando")
		}
		out, err := a.Mgr.GGRun(node, cwd(), 0, cmd...)
		if err != nil {
			warn("gg run: %v", err)
		}
		fmt.Print(out)
	case "config":
		// pasar tal cual a gg config
		ggBin := egress.FindBin("gg")
		if ggBin == "" {
			fatal("gg: binario no encontrado en %s", paths.BinDir())
		}
		out, err := runRaw(ggBin, args[1:]...)
		if err != nil {
			fatal("gg config: %v", err)
		}
		fmt.Print(out)
	default:
		fatal("gg: subcomando desconocido %s", args[0])
	}
}

// ------------------------------ probe/status/doctor/logs -------------------

func doProbe(a *app.App) {
	p := a.ProbeCurrent()
	if p.Err != "" {
		fmt.Printf("probe falló: %s\n", p.Err)
		os.Exit(1)
	}
	fmt.Printf("ip=%s warp=%s (vía %s)\n", p.IP, p.Warp, orDefault(p.Through, "directo"))
}

func doStatus(a *app.App) {
	st := a.Status()
	fmt.Printf("modo     : %s\n", st["mode"])
	fmt.Printf("router   : 127.0.0.1:%d (up=%v)\n", st["router_port"], st["router_up"])
	def := st["agent_default"].(string)
	fmt.Println("agentes  :")
	for _, s := range st["agents"].([]map[string]any) {
		bin := orDefault(s["bin"].(string), "FALTA")
		mark := ""
		if s["id"].(string) == def {
			mark = "  (default)"
		}
		fmt.Printf("  %-10s %s%s\n", s["id"], bin, mark)
	}
	tor := st["tor"].(egress.Status)
	fmt.Printf("tor      : running=%v\n", tor.Running)
	for _, s := range st["warp"].([]map[string]any) {
		state := "parado"
		if s["running"].(bool) {
			state = "corriendo"
		}
		fmt.Printf("warp %-12s puerto %-5d %s\n", s["name"], s["port"], state)
	}
	fmt.Println("binarios :")
	for _, n := range []string{"wgcf", "wireproxy", "tor", "gg"} {
		v := st["bins"].(map[string]string)[n]
		fmt.Printf("  %-11s %s\n", n, orDefault(v, "FALTA"))
	}
}

func doDoctor(a *app.App) {
	for _, c := range a.Doctor() {
		mark := "OK "
		if !c["ok"].(bool) {
			mark = "!! "
		}
		fmt.Printf("%s%-10s %s\n", mark, c["check"], c["detail"])
	}
}

func doLogs(args []string) {
	n := 80
	if len(args) > 0 {
		if v, err := strconv.Atoi(args[0]); err == nil {
			n = v
		}
	}
	l := xlog.New(paths.LogFile(), false)
	for _, line := range l.Tail(n) {
		fmt.Println(line)
	}
}

// ------------------------------ config ------------------------------------

func doConfig(a *app.App, args []string) {
	if len(args) == 0 || args[0] == "get" {
		fmt.Printf("mode            = %s\n", a.Cfg.Mode)
		fmt.Printf("agent           = %s\n", orDefault(a.Cfg.Agent, "(auto: primero instalado)"))
		fmt.Printf("warp_default    = %s\n", a.Cfg.WarpDefault)
		fmt.Printf("custom_proxy    = %s\n", a.Cfg.CustomProxy)
		fmt.Printf("router_port     = %d\n", a.Cfg.RouterPort)
		fmt.Printf("tor_socks       = %d\n", a.Cfg.TorSocks)
		fmt.Printf("tor_control     = %d\n", a.Cfg.TorControl)
		fmt.Printf("opencode_bin    = %s\n", orDefault(a.Cfg.OpenCodeBin, "(auto)"))
		fmt.Printf("pi_bin          = %s\n", orDefault(a.Cfg.AgentBins["pi"], "(auto)"))
		fmt.Printf("omp_bin         = %s\n", orDefault(a.Cfg.AgentBins["oh-my-pi"], "(auto)"))
		fmt.Printf("fallback_direct = %v\n", a.Cfg.FallbackDirect)
		return
	}
	switch args[0] {
	case "set":
		if len(args) < 3 {
			fatal("uso: occtl config set <clave> <valor>")
		}
		k, v := args[1], args[2]
		switch k {
		case "mode":
			a.Cfg.Mode = config.Mode(v)
		case "agent":
			if v != "" {
				if _, ok := ocman.AgentByID(v); !ok {
					fatal("agente desconocido: %s (opencode|pi|oh-my-pi)", v)
				}
			}
			a.Cfg.Agent = v
		case "warp_default":
			a.Cfg.WarpDefault = v
		case "custom_proxy":
			a.Cfg.CustomProxy = v
		case "router_port", "tor_socks", "tor_control":
			n, err := strconv.Atoi(v)
			if err != nil {
				fatal("valor de %s debe ser número", k)
			}
			switch k {
			case "router_port":
				a.Cfg.RouterPort = n
			case "tor_socks":
				a.Cfg.TorSocks = n
			case "tor_control":
				a.Cfg.TorControl = n
			}
		case "opencode_bin":
			a.Cfg.OpenCodeBin = v
		case "pi_bin":
			a.Cfg.SetAgentBin("pi", v)
		case "omp_bin":
			a.Cfg.SetAgentBin("oh-my-pi", v)
		case "fallback_direct":
			a.Cfg.FallbackDirect = v == "true" || v == "1"
		default:
			fatal("clave desconocida: %s", k)
		}
		if err := a.Cfg.Save(); err != nil {
			fatal("guardar: %v", err)
		}
		ok("%s = %s", k, v)
	default:
		fatal("config: uso get|set")
	}
}

// ------------------------------ helpers -----------------------------------

func fatal(f string, args ...any) {
	fmt.Fprintf(os.Stderr, "occtl: "+f+"\n", args...)
	os.Exit(1)
}

func ok(f string, args ...any)   { fmt.Printf("[+] "+f+"\n", args...) }
func warn(f string, args ...any) { fmt.Printf("[!] "+f+"\n", args...) }

func cwd() string {
	d, _ := os.Getwd()
	return d
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func runRaw(bin string, args ...string) (string, error) {
	out, err := exec.Command(bin, args...).CombinedOutput()
	return string(out), err
}
