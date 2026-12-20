// Probe de egress: GET https://cloudflare.com/cdn-cgi/trace a través del
// proxy dado (vacío = directo) y extracción de ip=/warp=.
package egress

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const traceURL = "https://cloudflare.com/cdn-cgi/trace"

// ProbeResult es el resultado del probe de traza.
type ProbeResult struct {
	IP      string `json:"ip"`
	Warp    string `json:"warp"`
	Through string `json:"through"` // proxy usado
	Err     string `json:"err,omitempty"`
}

// Probe consulta la traza vía el proxy ("" = directo) con timeout.
func Probe(proxy string, timeout time.Duration) ProbeResult {
	body, err := httpGetVia(proxy, traceURL, timeout)
	if err != nil {
		return ProbeResult{Through: proxy, Err: err.Error()}
	}
	r := ProbeResult{Through: proxy}
	for _, line := range strings.Split(body, "\n") {
		switch {
		case strings.HasPrefix(line, "ip="):
			r.IP = strings.TrimSpace(strings.TrimPrefix(line, "ip="))
		case strings.HasPrefix(line, "warp="):
			r.Warp = strings.TrimSpace(strings.TrimPrefix(line, "warp="))
		}
	}
	if r.IP == "" {
		r.Err = "respuesta sin ip="
	}
	return r
}

// BlockKey normaliza una IP a su bloque de cuota: /32 en IPv4, /64 en IPv6
// (como cuenta el gateway: por bloque, no por IP exacta).
func BlockKey(ip string) string {
	ip = strings.TrimSpace(strings.Split(ip, "%")[0])
	if ip == "" || ip == "unavailable" {
		return ""
	}
	if strings.Contains(ip, ":") {
		groups := expandIPv6(ip)
		if len(groups) >= 4 {
			return strings.Join(groups[:4], ":") + "::/64"
		}
		return ip
	}
	return ip + "/32"
}

// expandIPv6 devuelve los grupos de una IPv6 (o nil si no parsea).
func expandIPv6(ip string) []string {
	parts := strings.Split(ip, "::")
	switch len(parts) {
	case 1:
		return groupsOf(parts[0])
	case 2:
		left, right := groupsOf(parts[0]), groupsOf(parts[1])
		if left == nil || right == nil {
			return nil
		}
		missing := 8 - len(left) - len(right)
		if missing < 0 {
			return nil
		}
		for i := 0; i < missing; i++ {
			left = append(left, "0")
		}
		return append(left, right...)
	default:
		return nil
	}
}

func groupsOf(side string) []string {
	if side == "" {
		return []string{}
	}
	var out []string
	for _, tok := range strings.Split(side, ":") {
		if tok == "" || strings.Contains(tok, ".") || len(tok) > 4 {
			return nil
		}
		out = append(out, tok)
	}
	return out
}

// httpGetVia hace un GET con el transporte proxificado ("" = directo).
func httpGetVia(proxy, urlS string, timeout time.Duration) (string, error) {
	cl, err := clientFor(proxy, timeout)
	if err != nil {
		return "", err
	}
	resp, err := cl.Get(urlS)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return string(b), err
}

// clientFor construye un http.Client para el proxy dado.
func clientFor(proxy string, timeout time.Duration) (*http.Client, error) {
	jar, _ := cookiejar.New(nil)
	if proxy == "" {
		return &http.Client{Timeout: timeout, Jar: jar}, nil
	}
	u, err := url.Parse(proxy)
	if err != nil {
		return nil, err
	}
	switch u.Scheme {
	case "socks5", "socks5h":
		d := net.Dialer{Timeout: timeout}
		tr := &http.Transport{
			DialContext:         socksDialerFn(u, d, timeout),
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: timeout,
		}
		return &http.Client{Timeout: timeout, Jar: jar, Transport: tr}, nil
	case "http", "https":
		tr := &http.Transport{Proxy: http.ProxyURL(u)}
		return &http.Client{Timeout: timeout, Jar: jar, Transport: tr}, nil
	}
	return nil, fmt.Errorf("esquema de proxy no soportado: %s", u.Scheme)
}

// socksDialerFn construye un DialContext SOCKS5 hacia el proxy u.
func socksDialerFn(u *url.URL, d net.Dialer, timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	var user, pass string
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		return socks5Dial(ctx, d, u.Host, user, pass, addr, timeout)
	}
}

// socks5Dial implementa el handshake SOCKS5 (RFC 1928) manual.
func socks5Dial(ctx context.Context, d net.Dialer, proxyHost, user, pass, target string, timeout time.Duration) (net.Conn, error) {
	host, portStr, _ := net.SplitHostPort(target)
	port, _ := strconv.Atoi(portStr)
	c, err := d.DialContext(ctx, "tcp", proxyHost)
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(timeout))
	hasAuth := user != "" || pass != ""
	// Greeting.
	var methods []byte
	if hasAuth {
		methods = []byte{0x00, 0x02}
	} else {
		methods = []byte{0x00}
	}
	if _, err := c.Write([]byte{5, byte(len(methods))}); err != nil {
		c.Close()
		return nil, err
	}
	if _, err := c.Write(methods); err != nil {
		c.Close()
		return nil, err
	}
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(c, hdr); err != nil || hdr[0] != 5 {
		c.Close()
		return nil, fmt.Errorf("socks5: greeting inválido")
	}
	if hdr[1] == 0xFF {
		c.Close()
		return nil, fmt.Errorf("socks5: sin método aceptable")
	}
	if hdr[1] == 0x02 {
		u, p := []byte(user), []byte(pass)
		if len(u) > 255 || len(p) > 255 {
			c.Close()
			return nil, fmt.Errorf("socks5: credenciales demasiado largas")
		}
		cred := append([]byte{1, byte(len(u))}, u...)
		cred = append(cred, byte(len(p)))
		cred = append(cred, p...)
		if _, err := c.Write(cred); err != nil {
			c.Close()
			return nil, err
		}
		st := make([]byte, 2)
		if _, err := io.ReadFull(c, st); err != nil || st[1] != 0 {
			c.Close()
			return nil, fmt.Errorf("socks5: auth rechazada")
		}
	}
	// CONNECT con ATYP dominio.
	req := []byte{5, 1, 0, 3, byte(len(host))}
	req = append(req, host...)
	req = append(req, byte(port>>8), byte(port))
	if _, err := c.Write(req); err != nil {
		c.Close()
		return nil, err
	}
	ph := make([]byte, 4)
	if _, err := io.ReadFull(c, ph); err != nil || ph[1] != 0 {
		c.Close()
		return nil, fmt.Errorf("socks5: connect rechazado rep=%d", ph[1])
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
	default:
		c.Close()
		return nil, fmt.Errorf("socks5: atyp desconocido")
	}
	_ = c.SetDeadline(time.Time{})
	return c, nil
}
