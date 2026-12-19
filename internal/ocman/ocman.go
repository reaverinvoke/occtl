// Package ocman gestiona el proceso de opencode2: localiza el binario, arma
// el env (router local como HTTPS_PROXY + aislamiento XDG por egress) y lo
// ejecuta en la carpeta de trabajo indicada (TUI en terminal o serve).
package ocman

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"occtl/internal/config"
	"occtl/internal/paths"
	"occtl/internal/proc"
)

// Find busca el binario de opencode: config explícita, PATH y candidatos.
func Find() string {
	if c, _ := config.Load(); c != nil && c.OpenCodeBin != "" {
		if st, err := os.Stat(c.OpenCodeBin); err == nil && !st.IsDir() {
			return c.OpenCodeBin
		}
	}
	for _, name := range []string{"opencode2", "opencode"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "opencode2"),
		filepath.Join(home, ".local", "bin", "opencode"),
		"/usr/local/bin/opencode2",
		"/usr/bin/opencode2",
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// Session describe una sesión de opencode con su egress.
type Session struct {
	Mode      config.Mode `json:"mode"`
	WarpName  string      `json:"warp_name,omitempty"`
	Cwd       string      `json:"cwd"`
	Pid       int         `json:"pid"`
	StartedAt string      `json:"started_at"`
	Router    string      `json:"router"` // http://127.0.0.1:port
}

// Env arma el entorno para el hijo: router local como proxy + aislamiento
// XDG por modo (cada egress es una instancia separada de opencode).
func Env(routerURL string, extra map[string]string) []string {
	env := append([]string{}, os.Environ()...)
	set := func(kv ...string) { env = append(env, kv...) }
	set("HTTPS_PROXY="+routerURL, "HTTP_PROXY="+routerURL, "ALL_PROXY="+routerURL,
		"NO_PROXY=localhost,127.0.0.1,::1")
	for k, v := range extra {
		set(k + "=" + v)
	}
	return env
}

// IsolatedEnvDirs devuelve XDG_* aislados para el modo (evita que dos
// sesiones con egress distintos se pisen config/estado/datos).
func IsolatedEnvDirs(mode config.Mode, warpName string) (cfgDir, stateDir, dataDir string) {
	base := filepath.Join(paths.SessionEnvBase(), string(mode))
	if mode == config.ModeWarp {
		base = filepath.Join(paths.SessionEnvBase(), "warp", warpName)
	}
	return filepath.Join(base, "config"),
		filepath.Join(base, "state"),
		filepath.Join(base, "data")
}

// Run abre opencode en cwd (TUI: stdin del terminal actual) con el env dado.
// Devuelve el PID y espera a que termine si wait=true.
func Run(bin, cwd string, env []string, args []string, wait bool) (int, error) {
	if bin == "" {
		return 0, fmt.Errorf("binario opencode no encontrado (configuralo con occtl config opencode_bin <ruta>)")
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	if wait {
		_ = cmd.Wait()
	} else {
		_ = cmd.Process.Release()
	}
	return pid, nil
}

// ServeArranca opencode serve (daemon de fondo) con env dado; para la GUI
// que necesita el servicio corriendo mientras se usa el TUI aparte.
func ServeArranca(bin string, env []string, port int) (int, error) {
	if bin == "" {
		return 0, fmt.Errorf("binario opencode no encontrado")
	}
	args := []string{"serve"}
	if port > 0 {
		args = append(args, "--port", strconv.Itoa(port))
	}
	log := filepath.Join(paths.StateRoot(), "logs", "opencode-serve.log")
	pid, err := proc.Spawn(log, bin, args...)
	_ = env // serve hereda el env del proceso occtl que lo lanza
	return pid, err
}
