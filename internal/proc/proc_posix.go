//go:build !windows

package proc

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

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

// Alive verifica con kill(0) si el PID vive (kill(0) no mata: solo reporta).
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
