// Package proc ejecuta comandos externos capturando salida y PID, con
// matado por ProcessGroup para que wireproxy/tor mueran limpio.
package proc

import (
	"bytes"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Run ejecuta cmd y devuelve stdout+stderr combinados. timeout<=0 = sin límite.
func Run(timeout time.Duration, name string, args ...string) (string, error) {
	ctx := context.Background()
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

// PortOpen hace un dial TCP corto para ver si un puerto local escucha.
func PortOpen(host string, port int, timeout time.Duration) bool {
	if port <= 0 {
		return false
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// FreePort devuelve el primer puerto libre >= base, evitando los ocupados.
func FreePort(base int, taken map[int]bool) int {
	for p := base; p < base+200; p++ {
		if taken[p] {
			continue
		}
		if !PortOpen("127.0.0.1", p, 200*time.Millisecond) {
			return p
		}
	}
	return base
}

// ReadPidFile lee un PID de un archivo y valida que viva.
func ReadPidFile(path string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return 0
	}
	if !Alive(pid) {
		return 0
	}
	return pid
}

// WritePidFile escribe el PID a un archivo (0600, contiene identidad).
func WritePidFile(path string, pid int) error {
	return os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0o600)
}

func dirOf(p string) string {
	return filepath.Dir(p)
}
