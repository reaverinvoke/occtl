// Package egress gestiona los modos de salida de red de opencode:
// direct, WARP (wgcf+wireproxy), gg (daeuniverse/gg) y Tor embebido.
// Cada modo expone el mismo contrato: Up() deja andando un proxy local
// (http:// o socks5h:// en 127.0.0.1) y Down() lo baja.
package egress

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"occtl/internal/config"
	"occtl/internal/paths"
	"occtl/internal/proc"
	"occtl/internal/xlog"
)

// Estado de un backend de egress.
type Status struct {
	Mode    config.Mode `json:"mode"`
	Running bool        `json:"running"`
	Proxy   string      `json:"proxy,omitempty"` // URL local expuesta
	PID     int         `json:"pid,omitempty"`
	Detail  string      `json:"detail,omitempty"`
}

// Manager agrupa los backends y la config.
type Manager struct {
	cfg *config.Config
	log *xlog.Logger
}

// New crea el manager.
func New(cfg *config.Config, log *xlog.Logger) *Manager {
	if log == nil {
		log = xlog.Discard()
	}
	return &Manager{cfg: cfg, log: log}
}

// ============================ binarios ====================================

// FindBin localiza un binario por nombre en BinDir o PATH.
func FindBin(name string) string {
	cand := filepath.Join(paths.BinDir(), name)
	if st, err := os.Stat(cand); err == nil && !st.IsDir() && isExecutable(cand) {
		return cand
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func isExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode()&0o111 != 0
}

// BinStatus reporta qué binarios están disponibles (para la UI/doctor).
func BinStatus() map[string]string {
	out := map[string]string{}
	for _, n := range []string{"wgcf", "wireproxy", "tor", "gg", "opencode2", "opencode"} {
		if p := FindBin(n); p != "" {
			out[n] = p
		} else {
			out[n] = ""
		}
	}
	return out
}

// ============================ direct ======================================

// DirectStatus: siempre "running", sin proxy.
func (m *Manager) DirectStatus() Status {
	return Status{Mode: config.ModeDirect, Running: true, Detail: "salida por la IP del ISP"}
}

// TorStatus expone el estado del Tor embebido.
func (m *Manager) TorStatus() Status {
	pid := proc.ReadPidFile(filepath.Join(paths.TorRoot(), "tor.pid"))
	if pid == 0 {
		return Status{Mode: config.ModeTor, Running: false, Detail: "Tor embebido detenido"}
	}
	running := proc.PortOpen("127.0.0.1", m.cfg.TorSocks, 300*time.Millisecond)
	return Status{Mode: config.ModeTor, Running: running, PID: pid,
		Proxy: m.cfg.TorSocksURL(), Detail: "pid " + strconv.Itoa(pid)}
}

// ============================ WARP ========================================

// WarpUp asegura que el servicio WARP exista y su wireproxy escuche.
// Devuelve la URL http:// del proxy local.
func (m *Manager) WarpUp(name string) (string, error) {
	if name == "" {
		name = m.cfg.WarpDefault
	}
	svc, err := m.warpService(name)
	if err != nil {
		return "", err
	}
	if proc.PortOpen("127.0.0.1", svc.Port, 400*time.Millisecond) {
		proxy := "http://127.0.0.1:" + strconv.Itoa(svc.Port)
		return proxy, nil
	}
	// wireproxy -c conf (queda corriendo en segundo plano)
	wpBin := FindBin("wireproxy")
	if wpBin == "" {
		return "", fmt.Errorf("binario wireproxy no encontrado (ponelo en %s)", paths.BinDir())
	}
	logP := filepath.Join(paths.WarpRoot(), name, "wireproxy.log")
	pid, err := proc.Spawn(logP, wpBin, "-c", svcDirConf(name))
	if err != nil {
		return "", fmt.Errorf("arrancar wireproxy: %w", err)
	}
	// Esperar a que el puerto escuche (hasta 8s).
	for i := 0; i < 40; i++ {
		if proc.PortOpen("127.0.0.1", svc.Port, 300*time.Millisecond) {
			_ = proc.WritePidFile(filepath.Join(paths.WarpRoot(), name, "wireproxy.pid"), pid)
			proxy := "http://127.0.0.1:" + strconv.Itoa(svc.Port)
			m.log.Logf("warp %s: wireproxy pid=%d escuchando en %s", name, pid, proxy)
			return proxy, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	proc.Stop(pid)
	return "", fmt.Errorf("wireproxy no escuchó en el puerto %d (revisá %s)", svc.Port, logP)
}

// WarpDown baja el wireproxy de un servicio.
func (m *Manager) WarpDown(name string) {
	if name == "" {
		name = m.cfg.WarpDefault
	}
	pidFile := filepath.Join(paths.WarpRoot(), name, "wireproxy.pid")
	if pid := proc.ReadPidFile(pidFile); pid > 0 {
		proc.Stop(pid)
		m.log.Logf("warp %s: wireproxy pid=%d detenido", name, pid)
	}
	_ = os.Remove(pidFile)
}

// WarpAdd crea un servicio nuevo: registra cuenta con wgcf (--accept-tos),
// genera el perfil WireGuard, asigna puerto y escribe el conf de wireproxy.
func (m *Manager) WarpAdd(name string) (*config.WarpService, error) {
	if !validWarpName(name) {
		return nil, fmt.Errorf("nombre inválido: %q (usá [a-z0-9][a-z0-9-]{0,31})", name)
	}
	services, _ := config.WarpServices()
	for _, s := range services {
		if s.Name == name {
			return &s, nil // idempotente
		}
	}
	wgcf := FindBin("wgcf")
	wp := FindBin("wireproxy")
	if wgcf == "" || wp == "" {
		return nil, fmt.Errorf("faltan binarios wgcf/wireproxy en %s", paths.BinDir())
	}
	dir := filepath.Join(paths.WarpRoot(), name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// wgcf register --accept-tos --config <dir>/wgcf-account.toml
	acct := filepath.Join(dir, "wgcf-account.toml")
	if _, err := proc.Run(60*time.Second, wgcf, "register", "--accept-tos", "--config", acct); err != nil {
		return nil, fmt.Errorf("wgcf register: %w (¿red bloqueada?)", err)
	}
	// wgcf generate --config ... --profile .../wgcf-profile.conf
	prof := filepath.Join(dir, "wgcf-profile.conf")
	if _, err := proc.Run(30*time.Second, wgcf, "generate", "--config", acct, "--profile", prof); err != nil {
		return nil, fmt.Errorf("wgcf generate: %w", err)
	}
	_ = os.Chmod(acct, 0o600)
	_ = os.Chmod(prof, 0o600)

	// Puerto: primer libre >= 42902 evitando los ya asignados.
	taken := map[int]bool{}
	for _, s := range services {
		taken[s.Port] = true
	}
	port := proc.FreePort(42902, taken)

	// Conf de wireproxy: tunel userspace WireGuard con proxy HTTP local.
	conf := svcDirConf(name)
	if err := os.WriteFile(conf, []byte(wireproxyConf(prof)), 0o600); err != nil {
		return nil, err
	}
	svc := config.WarpService{
		Name: name, Port: port,
		Account: "wgcf-account.toml", Profile: "wgcf-profile.conf",
		Created: time.Now().UTC(),
	}
	services = append(services, svc)
	if err := config.SaveWarpServices(services, m.cfg.WarpDefault); err != nil {
		return nil, err
	}
	m.log.Logf("warp %s: cuenta registrada, puerto %d", name, port)
	return &svc, nil
}

// WarpRotate: cuenta nueva para el servicio (IPv6 /64 nueva).
// Guarda respaldo de la cuenta vieja.
func (m *Manager) WarpRotate(name string) error {
	if _, err := m.warpService(name); err != nil {
		return err
	}
	m.WarpDown(name)
	dir := filepath.Join(paths.WarpRoot(), name)
	acct := filepath.Join(dir, "wgcf-account.toml")
	prof := filepath.Join(dir, "wgcf-profile.conf")
	wgcf := FindBin("wgcf")
	if wgcf == "" {
		return fmt.Errorf("wgcf no encontrado")
	}
	if _, err := os.Stat(acct); err == nil {
		_ = os.Rename(acct, acct+".bak-"+time.Now().UTC().Format("20060102-150405"))
	}
	if _, err := proc.Run(60*time.Second, wgcf, "register", "--accept-tos", "--config", acct); err != nil {
		return fmt.Errorf("wgcf register: %w", err)
	}
	if _, err := proc.Run(30*time.Second, wgcf, "generate", "--config", acct, "--profile", prof); err != nil {
		return fmt.Errorf("wgcf generate: %w", err)
	}
	_ = os.Chmod(acct, 0o600)
	_ = os.Chmod(prof, 0o600)
	_, upErr := m.WarpUp(name)
	return upErr
}

// WarpList devuelve estado de cada servicio (pid, puerto, egress).
func (m *Manager) WarpList() []map[string]any {
	services, _ := config.WarpServices()
	var out []map[string]any
	for _, s := range services {
		pid := proc.ReadPidFile(filepath.Join(paths.WarpRoot(), s.Name, "wireproxy.pid"))
		out = append(out, map[string]any{
			"name":    s.Name,
			"port":    s.Port,
			"running": pid > 0 && proc.PortOpen("127.0.0.1", s.Port, 300*time.Millisecond),
			"pid":     pid,
		})
	}
	return out
}

func (m *Manager) warpService(name string) (*config.WarpService, error) {
	_, m2 := config.WarpServices()
	if s, ok := m2[name]; ok {
		return s, nil
	}
	// Crearlo on-demand (mismo comportamiento que el lanzador de referencia).
	return m.WarpAdd(name)
}

func svcDirConf(name string) string {
	return filepath.Join(paths.WarpRoot(), name, "wireproxy.conf")
}

func wireproxyConf(profilePath string) string {
	return "WGConfig = " + profilePath + "\n\n[http]\nBindAddress = 127.0.0.1:0\n"
}

func validWarpName(n string) bool {
	if len(n) == 0 || len(n) > 32 {
		return false
	}
	for i, c := range n {
		ok := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' && i > 0
		if !ok {
			return false
		}
	}
	switch n {
	case "init", "list", "add", "rm", "default", "paths", "direct", "tor", "all":
		return false
	}
	return true
}

// ============================ Tor embebido ================================

// TorUp arranca el Tor embebido (usuario, sin root) si no vive.
// Devuelve la URL socks5h:// del SOCKS local.
func (m *Manager) TorUp() (string, error) {
	if pid := m.torPID(); pid > 0 {
		if proc.PortOpen("127.0.0.1", m.cfg.TorSocks, 400*time.Millisecond) {
			return m.cfg.TorSocksURL(), nil
		}
		proc.Stop(pid) // zombie: puerto no escucha
	}
	tor := FindBin("tor")
	if tor == "" {
		return "", fmt.Errorf("binario tor no encontrado (ponelo en %s)", paths.BinDir())
	}
	if err := m.writeTorrc(); err != nil {
		return "", err
	}
	pid, err := proc.Spawn(paths.TorLog(), tor, "-f", paths.Torrc(), "--DataDirectory", paths.TorRoot(), "--SocksPort", strconv.Itoa(m.cfg.TorSocks))
	if err != nil {
		return "", fmt.Errorf("arrancar tor: %w", err)
	}
	// Esperar el SOCKS (hasta 40s: arranque de circuitos).
	for i := 0; i < 80; i++ {
		if proc.PortOpen("127.0.0.1", m.cfg.TorSocks, 300*time.Millisecond) {
			_ = proc.WritePidFile(filepath.Join(paths.TorRoot(), "tor.pid"), pid)
			_ = writeTorMeta(pid, m.cfg.TorSocks, m.cfg.TorControl)
			m.log.Logf("tor: pid=%d socks=%d", pid, m.cfg.TorSocks)
			return m.cfg.TorSocksURL(), nil
		}
		if !proc.Alive(pid) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	proc.Stop(pid)
	return "", fmt.Errorf("tor no abrió el SOCKS (revisá %s)", paths.TorLog())
}

// TorDown detiene el Tor embebido.
func (m *Manager) TorDown() {
	if pid := m.torPID(); pid > 0 {
		proc.Stop(pid)
		m.log.Logf("tor: pid=%d detenido", pid)
	}
	_ = os.Remove(filepath.Join(paths.TorRoot(), "tor.pid"))
}

// TorRotate envía SIGNAL NEWNYM al puerto de control (cookie auth sin red).
func (m *Manager) TorRotate() error {
	if m.torPID() == 0 {
		_, err := m.TorUp()
		if err != nil {
			return err
		}
	}
	cookie, err := os.ReadFile(filepath.Join(paths.TorRoot(), "control_auth_cookie"))
	if err == nil {
		_ = torControl(m.cfg.TorControl, cookie, "SIGNAL NEWNYM")
		m.log.Logf("tor: NEWNYM enviado")
		return nil
	}
	return fmt.Errorf("sin cookie de control; rotación requiere Tor corriendo")
}

func (m *Manager) torPID() int {
	return proc.ReadPidFile(filepath.Join(paths.TorRoot(), "tor.pid"))
}

func (m *Manager) writeTorrc() error {
	if err := os.MkdirAll(paths.TorRoot(), 0o700); err != nil {
		return err
	}
	s := "SocksPort " + strconv.Itoa(m.cfg.TorSocks) + " 127.0.0.1\n" +
		"ControlPort " + strconv.Itoa(m.cfg.TorControl) + "\n" +
		"CookieAuthentication 1\n" +
		"DataDirectory " + paths.TorRoot() + "\n" +
		"Log notice file " + paths.TorLog() + "\n" +
		"ExcludeExitNodes {cn},{ru},{vn},{ir}\n" + // exit nodes problemáticos
		"StrictNodes 1\n"
	return os.WriteFile(paths.Torrc(), []byte(s), 0o600)
}

func writeTorMeta(pid, socks, control int) error {
	raw, _ := json.Marshal(map[string]int{"pid": pid, "socks": socks, "control": control})
	return os.WriteFile(paths.TorMeta(), raw, 0o600)
}

// torControl: handshake mínimo del protocolo de control con cookie.
func torControl(port int, cookie []byte, cmd string) error {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 3*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	// AUTHENTICATE <cookie en hex>
	_, _ = c.Write([]byte("AUTHENTICATE " + hex.EncodeToString(cookie) + "\r\n"))
	buf := make([]byte, 512)
	_, _ = c.Read(buf) // 250 OK
	_, _ = c.Write([]byte(cmd + "\r\n"))
	_, _ = c.Read(buf)
	return nil
}

// ============================ gg ==========================================

// GGRun ejecuta un comando con gg delante (modo proxy por comando).
// gg se configura con `gg config -w node=<share-link>`.
func (m *Manager) GGRun(node, cwd string, timeout time.Duration, args ...string) (string, error) {
	gg := FindBin("gg")
	if gg == "" {
		return "", fmt.Errorf("binario gg no encontrado (ponelo en %s)", paths.BinDir())
	}
	if node != "" {
		if _, err := proc.Run(20*time.Second, gg, "config", "-w", "node="+node); err != nil {
			return "", fmt.Errorf("gg config: %w", err)
		}
	}
	full := append([]string{gg}, args...)
	cmd := exec.Command(full[0], full[1:]...)
	cmd.Dir = cwd
	var buf strings.Builder
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	ctx := timeout
	_ = ctx
	if err := cmd.Run(); err != nil {
		return buf.String(), err
	}
	return buf.String(), nil
}

// ============================ probes ======================================

// ---- helpers HTTP mínimos para no importar net/http en dos sitios --------

// ValidateProxyURL revisa que sea socks5(h):// o http(s):// con host y puerto.
func ValidateProxyURL(s string) error {
	u, err := url.Parse(s)
	if err != nil {
		return err
	}
	switch u.Scheme {
	case "socks5", "socks5h", "http", "https":
	default:
		return fmt.Errorf("esquema no soportado: %s", u.Scheme)
	}
	if u.Host == "" || u.Port() == "" {
		return fmt.Errorf("falta host o puerto")
	}
	return nil
}
