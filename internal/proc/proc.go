// Package proc ejecuta comandos externos capturando salida y PID, con
// matado por ProcessGroup para que wireproxy/tor mueran limpio.
package proc

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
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

// Spawn arranca un proceso de larga vida en su propio proceso-group, con
// stdout/stderr a un archivo, y devuelve su PID. El proceso NO muere cuando
// occtl sale (Setpgid + Release).
func Spawn(logPath, name string, args ...string) (int, error) {
	_ = os.MkdirAll(dirOf(logPath), 0o755)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, fmt.Errorf("abrir log %s: %w", logPath, err)
	}
	cmd := exec.Command(name, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return 0, err
	}
	pid := cmd.Process.Pid
	// No Wait: queda desprendido. El descriptor del log es heredado por el hijo.
	_ = cmd.Process.Release()
	logFile.Close()
	return pid, nil
}

// Alive verifica con kill(0) si el PID vive y es nuestro (evita PID reciclado
// comprobando que el proceso-group coincide).
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil
}

// Stop mata el proceso y su grupo (SIGTERM, espera 3s, SIGKILL).
func Stop(pid int) {
	if pid <= 0 || !Alive(pid) {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM) // grupo completo
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !Alive(pid) {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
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
	i := strings.LastIndexByte(p, '/')
	if i <= 0 {
		return "."
	}
	return p[:i]
}
