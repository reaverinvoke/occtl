// Package router implementa el router local HTTP: escucha en 127.0.0.1:<port>
// y reenvía todo CONNECT (y GET/POST con URL absoluta) hacia el upstream
// activo (http:// de wireproxy, socks5h:// de Tor, o http:// custom).
// opencode apunta acá vía HTTPS_PROXY; cambiar el upstream no requiere
// tocar el env de opencode: el router decide a dónde sale cada byte.
package router

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"occtl/internal/paths"
	"occtl/internal/proc"
	"occtl/internal/xlog"
)

// Router es el servidor de proxy local con upstream mutable.
type Router struct {
	mu       sync.Mutex
	upstream atomic.Value // string: "" = directo
	listener net.Listener
	log      *xlog.Logger
	port     int
	quit     chan struct{}
}

// New crea el router para el puerto dado.
func New(port int, log *xlog.Logger) *Router {
	if log == nil {
		log = xlog.Discard()
	}
	return &Router{port: port, log: log, quit: make(chan struct{})}
}

// Start escucha en 127.0.0.1:port y atiende conexiones en goroutines.
func (r *Router) Start() error {
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(r.port))
	if err != nil {
		return fmt.Errorf("router: listen 127.0.0.1:%d: %w", r.port, err)
	}
	r.listener = l
	go r.serveLoop()
	r.log.Logf("router: escuchando en http://127.0.0.1:%d (upstream=%q)", r.port, r.Upstream())
	return nil
}

// Stop cierra el listener y las conexiones activas.
func (r *Router) Stop() {
	close(r.quit)
	if r.listener != nil {
		r.listener.Close()
	}
}

// SetUpstream cambia el upstream ("" = directo). Es atómico: las conexiones
// nuevas usan el nuevo upstream inmediatamente.
func (r *Router) SetUpstream(u string) {
	r.upstream.Store(u)
	r.log.Logf("router: upstream -> %s", orDefault(u, "directo"))
}

// Upstream devuelve el upstream actual.
func (r *Router) Upstream() string {
	if v, ok := r.upstream.Load().(string); ok {
		return v
	}
	return ""
}

// currentUpstream devuelve el upstream vigente para ATENDER una conexión.
// El meta es la fuente de verdad compartida: otro proceso occtl (CLI o GUI)
// puede cambiar el egress mientras este router vive (Apply → SetUpstreamFile);
// leerlo por conexión hace que el cambio de egress funcione entre procesos.
// Sin meta (o de otro puerto) cae al valor en memoria.
func (r *Router) currentUpstream() string {
	if port, up := ReadRouterMeta(); port == r.port {
		return up
	}
	return r.Upstream()
}

func (r *Router) serveLoop() {
	for {
		conn, err := r.listener.Accept()
		if err != nil {
			select {
			case <-r.quit:
				return
			default:
			}
			continue
		}
		go r.serveConn(conn)
	}
}

// serveConn atiende una conexión cliente (HTTP CONNECT o proxy absoluto).
func (r *Router) serveConn(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	target := req.URL.Host
	if target == "" {
		httpError(c, 400, "falta host")
		return
	}
	if req.Method != http.MethodConnect {
		// Proxy HTTP clásico: reenviar la request absoluta al upstream.
		r.servePlainHTTP(c, req)
		return
	}
	// CONNECT: túnel bidireccional vía el upstream actual.
	up := r.currentUpstream()
	if up == "" {
		// Directo: dial al target y relay (el caso faltaba: panic nil en raw).
		d, err := net.DialTimeout("tcp", target, 15*time.Second)
		if err != nil {
			r.log.Logf("router: dial directo %s: %v", target, err)
			httpError(c, 502, "dial directo falló")
			return
		}
		defer d.Close()
		fmt.Fprint(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
		relay(c, d)
		return
	}
	raw, err := r.dialUpstream(up)
	if err != nil {
		r.log.Logf("router: dial upstream %s: %v", up, err)
		httpError(c, 502, "upstream no disponible")
		return
	}
	defer raw.Close()
	if err := socksOrPlainHandshake(up, raw, target); err != nil {
		r.log.Logf("router: handshake %s -> %s: %v", up, target, err)
		httpError(c, 502, "handshake upstream falló")
		return
	}
	fmt.Fprint(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
	relay(c, raw)
}

// dialUpstream abre la conexión al upstream proxied (socks5/http). En modo
// directo ("") serveConn hace el dial al target, acá no se llega.
func (r *Router) dialUpstream(up string) (net.Conn, error) {
	u, err := url.Parse(up)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if u.Port() == "" {
		if u.Scheme == "https" {
			host = net.JoinHostPort(u.Hostname(), "443")
		} else {
			host = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	return net.DialTimeout("tcp", host, 10*time.Second)
}

// socksOrPlainHandshake: si up es socks5h://, hace CONNECT SOCKS al target;
// si es http(s):// deja el túnel al proxy HTTP upstream (la request CONNECT
// se manda como texto normal). El modo directo se maneja en serveConn.
func socksOrPlainHandshake(up string, raw net.Conn, target string) error {
	u, err := url.Parse(up)
	if err != nil {
		return err
	}
	if u.Scheme == "socks5" || u.Scheme == "socks5h" {
		return socksConnect(raw, u, target)
	}
	// HTTP proxy: mandar CONNECT textual y esperar 2xx.
	fmt.Fprintf(raw, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
	resp, err := http.ReadResponse(bufio.NewReader(raw), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("upstream CONNECT -> %s", resp.Status)
	}
	return nil
}

// socksConnect: handshake SOCKS5 completo hacia target a través del conn.
func socksConnect(c net.Conn, u *url.URL, target string) error {
	var auth []byte
	if u.User != nil {
		pw, _ := u.User.Password()
		auth = append([]byte{1, byte(len(u.User.Username()))}, u.User.Username()...)
		auth = append(auth, byte(len(pw)))
		auth = append(auth, pw...)
	}
	// Greeting: 05 <len> 00 [02]
	g := []byte{5, 1, 0}
	if auth != nil {
		g = []byte{5, 2, 0, 2}
	}
	if _, err := c.Write(g); err != nil {
		return err
	}
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(c, hdr); err != nil || hdr[0] != 5 {
		return fmt.Errorf("socks5 greeting inválido")
	}
	if hdr[1] == 2 && auth != nil {
		if _, err := c.Write(auth); err != nil {
			return err
		}
		st := make([]byte, 2)
		if _, err := io.ReadFull(c, st); err != nil || st[1] != 0 {
			return fmt.Errorf("socks5 auth rechazada")
		}
	}
	host, portS, _ := net.SplitHostPort(target)
	port, _ := strconv.Atoi(portS)
	req := []byte{5, 1, 0, 3, byte(len(host))}
	req = append(req, host...)
	req = append(req, byte(port>>8), byte(port))
	if _, err := c.Write(req); err != nil {
		return err
	}
	ph := make([]byte, 4)
	if _, err := io.ReadFull(c, ph); err != nil || ph[1] != 0 {
		return fmt.Errorf("socks5 connect rechazado rep=%d", ph[1])
	}
	switch ph[3] {
	case 1:
		_, _ = io.ReadFull(c, make([]byte, 6))
	case 3:
		l := make([]byte, 1)
		_, _ = io.ReadFull(c, l)
		_, _ = io.ReadFull(c, make([]byte, int(l[0])+2))
	case 4:
		_, _ = io.ReadFull(c, make([]byte, 18))
	}
	return nil
}

// servePlainHTTP: proxy de URL absoluta (GET http://... vía el router).
func (r *Router) servePlainHTTP(c net.Conn, req *http.Request) {
	defer c.Close()
	up := r.currentUpstream()
	tr := &http.Transport{DisableKeepAlives: true}
	if up != "" {
		u, err := url.Parse(up)
		if err == nil {
			switch u.Scheme {
			case "socks5", "socks5h":
				tr.Proxy = nil
				tr.DialContext = dialViaSocks(u, 10*time.Second)
			default:
				tr.Proxy = http.ProxyURL(u)
			}
		}
	} else {
		// Directo con URL absoluta: sin transporte proxificado.
		_ = req.URL.Host
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		httpError(c, 502, err.Error())
		return
	}
	defer resp.Body.Close()
	w := bufio.NewWriter(c)
	fmt.Fprintf(w, "HTTP/1.1 %s\r\n", resp.Status)
	for k, vv := range resp.Header {
		for _, v := range vv {
			fmt.Fprintf(w, "%s: %s\r\n", k, v)
		}
	}
	fmt.Fprint(w, "\r\n")
	w.Flush()
	io.Copy(c, resp.Body)
}

func dialViaSocks(u *url.URL, timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := net.DialTimeout("tcp", u.Host, timeout)
		if err != nil {
			return nil, err
		}
		if err := socksConnect(c, u, addr); err != nil {
			c.Close()
			return nil, err
		}
		return c, nil
	}
}

func relay(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		defer func() { done <- struct{}{} }()
		_, _ = io.Copy(dst, src)
		if tc, ok := dst.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
}

func httpError(c net.Conn, code int, msg string) {
	fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		code, http.StatusText(code), len(msg), msg)
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// ---------------- integración con el manager de egress ---------------------

// Apply sube el router si no vive, apunta el upstream al proxy del modo
// pedido y devuelve la URL del router para HTTPS_PROXY.
func Apply(port int, proxyURL string, log *xlog.Logger) (string, error) {
	// Router por proceso de occtl (GUI o CLI daemon): si ya escucha el puerto,
	// reutilizar (setear upstream via archivo meta).
	if proc.PortOpen("127.0.0.1", port, 300*time.Millisecond) {
		if err := SetUpstreamFile(port, proxyURL); err != nil {
			return "", err
		}
		return "http://127.0.0.1:" + strconv.Itoa(port), nil
	}
	r := New(port, log)
	r.SetUpstream(proxyURL)
	if err := r.Start(); err != nil {
		return "", err
	}
	writeRouterMeta(port, proxyURL)
	go func() {
		<-r.quit
	}()
	// El router vive mientras el proceso viva (daemon en CLI, GUI en Wails).
	singletonMu.Lock()
	singleton = r
	singletonMu.Unlock()
	return "http://127.0.0.1:" + strconv.Itoa(port), nil
}

var (
	singletonMu sync.Mutex
	singleton   *Router
)

// SetUpstreamFile persiste el upstream activo (lo lee otro proceso occtl
// al reusar el puerto del router).
func SetUpstreamFile(port int, proxyURL string) error {
	return writeRouterMeta(port, proxyURL)
}

func writeRouterMeta(port int, upstream string) error {
	// OJO: "\n" concatenado (no dentro del raw string) para que el JSON sea
	// parseable; el literal `\n` escribía una barra + n y Unmarshal fallaba
	// siempre — el meta nunca sincronizó el egress entre procesos.
	raw := []byte(`{"port":` + strconv.Itoa(port) + `,"upstream":` + quoteJSON(upstream) + `}` + "\n")
	return os.WriteFile(paths.RouterMeta(), raw, 0o644)
}

func quoteJSON(s string) string {
	return `"` + s + `"` // sin caracteres de control en URLs de proxy
}

// ReadRouterMeta lee el upstream persistido.
func ReadRouterMeta() (port int, upstream string) {
	raw, err := os.ReadFile(paths.RouterMeta())
	if err != nil {
		return 0, ""
	}
	var m struct {
		Port     int    `json:"port"`
		Upstream string `json:"upstream"`
	}
	if json.Unmarshal(raw, &m) == nil {
		return m.Port, m.Upstream
	}
	return 0, ""
}

// IsUp dice si el puerto del router escucha.
func IsUp(port int) bool {
	return proc.PortOpen("127.0.0.1", port, 300*time.Millisecond)
}

// ProbeUpstreamMeta devuelve el upstream persistido en el meta (diagnóstico).
func ProbeUpstreamMeta() (port int, upstream string) {
	return ReadRouterMeta()
}
