package router

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeUpstream: un SOCKS5 falso mínimo que acepta CONNECT y echo-ea bytes.
func fakeSocks5(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			b := bufio.NewReader(c)
			// greeting
			h := make([]byte, 2)
			if _, err := b.Read(h); err != nil {
				return
			}
			if h[0] != 5 {
				return
			}
			n := int(h[1])
			methods := make([]byte, n)
			if _, err := b.Read(methods); err != nil {
				return
			}
			c.Write([]byte{5, 0}) // NO AUTH
			// request CONNECT
			ver := make([]byte, 4)
			if _, err := b.Read(ver); err != nil || ver[0] != 5 {
				return
			}
			if ver[3] == 3 {
				l := make([]byte, 1)
				b.Read(l)
				host := make([]byte, l[0])
				b.Read(host)
			}
			port := make([]byte, 2)
			b.Read(port)
			c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}) // rep=0, ipv4 0.0.0.0:0
			// echo relay
			buf := make([]byte, 64)
			for {
				n, err := c.Read(buf)
				if err != nil || n == 0 {
					return
				}
				c.Write(buf[:n])
			}
		}(c)
	}
}

// TestRouterConnectViaSocks: cliente CONNECT al router → handshake socks5 al
// upstream falso → echo de bytes bidireccional.
func TestRouterConnectViaSocks(t *testing.T) {
	// Upstream SOCKS5 falso.
	upLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer upLn.Close()
	upPort := upLn.Addr().(*net.TCPAddr).Port
	go fakeSocks5(upLn)

	// Router con upstream = socks5://127.0.0.1:<upPort>.
	rLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	routerPort := rLn.Addr().(*net.TCPAddr).Port
	rLn.Close() // liberar: el router hace su propio Listen en ese puerto

	r := New(routerPort, nil)
	r.SetUpstream(fmt.Sprintf("socks5://127.0.0.1:%d", upPort))
	// Arrancar manualmente con el listener de pruebas.
	l, err := net.Listen("tcp", "127.0.0.1:"+fmt.Sprint(routerPort))
	if err != nil {
		t.Fatal(err)
	}
	r.listener = l
	go r.serveLoop()
	defer r.Stop()

	// Cliente CONNECT.
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+fmt.Sprint(routerPort), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "CONNECT example.com:443 HTTP/1.1\r\nHost: example.com:443\r\n\r\n")
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if len(line) < 12 || line[:12] != "HTTP/1.1 200" {
		t.Fatalf("CONNECT no dio 200: %q", line)
	}
	// Consumir el resto del headers vacío.
	br.ReadString('\n')
	// Echo por el túnel.
	c.Write([]byte("hola-tunel"))
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 32)
	n, err := c.Read(buf)
	if err != nil || string(buf[:n]) != "hola-tunel" {
		t.Fatalf("echo falló: n=%d err=%v data=%q", n, err, buf[:max(n, 0)])
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// TestRouterConnectDirecto: upstream "" (directo) — CONNECT a un server HTTP
// local y un GET por el túnel. Regresión: antes había un panic (nil deref en
// raw.Close) y el CONNECT directo ni siquiera estaba implementado (502 fijo).
func TestRouterConnectDirecto(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "hola-directo")
	}))
	defer ts.Close()
	targetHost := strings.TrimPrefix(ts.URL, "http://")

	rLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	routerPort := rLn.Addr().(*net.TCPAddr).Port
	rLn.Close()

	r := New(routerPort, nil) // upstream "" = directo
	l, err := net.Listen("tcp", "127.0.0.1:"+fmt.Sprint(routerPort))
	if err != nil {
		t.Fatal(err)
	}
	r.listener = l
	go r.serveLoop()
	defer r.Stop()

	c, err := net.DialTimeout("tcp", "127.0.0.1:"+fmt.Sprint(routerPort), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", targetHost, targetHost)
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if len(line) < 12 || line[:12] != "HTTP/1.1 200" {
		t.Fatalf("CONNECT directo no dio 200: %q", line)
	}
	br.ReadString('\n') // fin de headers

	fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", targetHost)
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	data, err := io.ReadAll(br)
	if err != nil && len(data) == 0 {
		t.Fatalf("GET por el túnel falló: %v", err)
	}
	if !strings.Contains(string(data), "hola-directo") {
		t.Fatalf("respuesta inesperada por el túnel: %q", data[:max(len(data), 0)])
	}
}

// TestRouterMetaRoundtrip: el meta escrito debe ser JSON parseable y leerse
// igual. Regresión: el raw string con `\n` escribía backslash-n literal y el
// Unmarshal fallaba siempre — el meta (fuente de verdad del egress entre
// procesos CLI/GUI) nunca sincronizó.
func TestRouterMetaRoundtrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OCCTL_STATE", dir)

	writeRouterMeta(8899, "socks5://127.0.0.1:9050")
	port, up := ReadRouterMeta()
	if port != 8899 || up != "socks5://127.0.0.1:9050" {
		t.Fatalf("roundtrip: got port=%d up=%q (quería 8899 socks5://127.0.0.1:9050)", port, up)
	}
	writeRouterMeta(8899, "")
	if p, up := ReadRouterMeta(); p != 8899 || up != "" {
		t.Fatalf("clear: got port=%d up=%q (quería 8899 \"\")", p, up)
	}
}
